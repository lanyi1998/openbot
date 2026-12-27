package controllers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"project/internal/bots"
	"project/internal/config"
	"project/internal/credentials"
	"project/internal/database"
	"project/internal/models"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const gatewayMarker = "{KEY}"

func gatewayBaseURL() string {
	return bots.ControlURL(config.GlobalConfig.Server.Port, "/api/v1/internal/apis")
}

func gatewayEnabled(row models.GatewayAPI) bool { return row.Enabled == nil || *row.Enabled }

func (ct *Ctx) AdminAPIList(c *gin.Context) {
	var rows []models.GatewayAPI
	if database.GetDB().Order("name, host").Find(&rows).Error != nil {
		adminFail(c, 500, "加载 API 失败")
		return
	}
	for i := range rows {
		enabled := gatewayEnabled(rows[i])
		rows[i].Enabled = &enabled
	}
	adminJSON(c, gin.H{"apis": rows, "baseUrl": gatewayBaseURL()})
}

// Compare decoded paths only when intermediaries cannot reinterpret their segments.
func validGatewayPath(u *url.URL) bool {
	escaped := strings.ToLower(u.EscapedPath())
	if strings.Contains(escaped, "%2f") || strings.ContainsAny(u.Path, "\\%;\x00\r\n") {
		return false
	}
	return u.Path == "" || path.Clean(u.Path) == u.Path || path.Clean(u.Path)+"/" == u.Path
}

func (ct *Ctx) AdminAPISave(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	var input struct {
		models.GatewayAPI
		Key string `json:"key"`
	}
	if c.ShouldBindJSON(&input) != nil {
		adminFail(c, 400, "请求格式不正确")
		return
	}
	row := input.GatewayAPI
	row.Name = strings.TrimSpace(row.Name)
	if row.Name == "" || len([]rune(row.Name)) > 100 {
		adminFail(c, 400, "请填写 1–100 字的 API 名称")
		return
	}
	row.Endpoint = strings.TrimSpace(row.Endpoint)
	if !strings.Contains(row.Endpoint, "://") {
		row.Endpoint = "https://" + row.Endpoint
	}
	u, err := url.Parse(row.Endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || !validGatewayPath(u) || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || len(row.Endpoint) > 2048 || len(input.Key) > 8192 || strings.ContainsAny(input.Key, "\r\n") {
		adminFail(c, 400, "请填写完整的 HTTPS API 地址和 API Key")
		return
	}
	u.Host = strings.ToLower(u.Host)
	row.Endpoint = u.String()
	db := database.GetDB()
	create := row.ID == ""
	if create {
		row.ID = uuid.NewString()
		enabled := gatewayEnabled(row)
		row.Enabled = &enabled
	} else {
		var old models.GatewayAPI
		if db.Where("id = ?", row.ID).First(&old).Error != nil {
			adminFail(c, 404, "API 不存在")
			return
		}
		row.Secret = old.Secret
		row.SuccessCount, row.FailureCount = old.SuccessCount, old.FailureCount
		enabled := gatewayEnabled(old)
		if row.Enabled != nil {
			enabled = *row.Enabled
		}
		row.Enabled = &enabled
		if row.Endpoint != old.Endpoint {
			previous, err := url.Parse(old.Endpoint)
			if err != nil || previous.Host != u.Host {
				row.Secret = ""
			}
		}
	}
	if input.Key != "" {
		row.Secret, err = credentials.Encrypt(config.GlobalConfig.Jwt.Secret, "openbot-api-v1:"+row.ID, input.Key)
		if err != nil {
			adminFail(c, 500, "密钥加密失败")
			return
		}
	}
	if row.Secret == "" {
		adminFail(c, 400, "请填写 API Key，更换主机时需重新填写")
		return
	}
	if create {
		err = db.Create(&row).Error
	} else {
		err = db.Model(&row).Select("*").Updates(&row).Error
	}
	if err != nil {
		adminFail(c, 500, "保存 API 失败")
		return
	}
	adminJSON(c, row)
}

func (ct *Ctx) AdminAPIDelete(c *gin.Context) {
	if database.GetDB().Where("id = ?", c.Param("id")).Delete(&models.GatewayAPI{}).Error != nil {
		adminFail(c, 500, "删除 API 失败")
		return
	}
	adminJSON(c, nil)
}

var gatewayClient = &http.Client{
	Timeout:       60 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (ct *Ctx) BotAPI(c *gin.Context) {
	var row models.GatewayAPI
	if database.GetDB().Where("id = ?", c.Param("id")).First(&row).Error != nil {
		c.Status(http.StatusUnauthorized)
		return
	}
	if !gatewayEnabled(row) {
		c.Status(http.StatusForbidden)
		return
	}
	target, err := url.Parse(row.Endpoint)
	if err != nil || target.Scheme != "https" || target.Host == "" || target.User != nil {
		c.Status(http.StatusInternalServerError)
		return
	}
	const limit = 8 << 20
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	if err != nil {
		c.Status(413)
		return
	}
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil {
		c.Status(400)
		return
	}
	key, err := credentials.Decrypt(config.GlobalConfig.Jwt.Secret, "openbot-api-v1:"+row.ID, row.Secret)
	if err != nil || key == "" {
		c.Status(500)
		return
	}
	headers := make(http.Header)
	found := false
	for name, values := range c.Request.Header {
		switch name {
		case "Host", "Cookie", "Connection", "Transfer-Encoding", "Content-Length", "Upgrade", "Proxy-Authorization", "Accept-Encoding", "Te", "Trailer", "Keep-Alive", "Proxy-Connection":
			continue
		}
		for _, value := range values {
			raw := strings.TrimPrefix(value, "Bearer ")
			if raw == gatewayMarker {
				value = strings.Replace(value, raw, key, 1)
				found = true
			} else if name != "Content-Type" && name != "Accept" {
				continue
			}
			headers.Add(name, value)
		}
	}
	if replaceParams(query, key) {
		found = true
	}
	media, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	switch media {
	case "application/x-www-form-urlencoded":
		form, err := url.ParseQuery(string(body))
		if err != nil {
			c.Status(400)
			return
		}
		if replaceParams(form, key) {
			found = true
			body = []byte(form.Encode())
		}
	case "application/json":
		marker, _ := json.Marshal(gatewayMarker)
		if bytes.Contains(body, marker) {
			if !json.Valid(body) {
				c.Status(400)
				return
			}
			encoded, _ := json.Marshal(key)
			found = true
			body = bytes.ReplaceAll(body, marker, encoded)
		}
	}
	if !found {
		c.Status(401)
		return
	}
	target.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(c.Request.Context(), c.Request.Method, target.String(), bytes.NewReader(body))
	if err != nil {
		c.Status(400)
		return
	}
	req.Header = headers
	resp, err := gatewayClient.Do(req)
	if err != nil {
		recordGatewayCall(row.ID, false)
		c.Status(502)
		return
	}
	defer resp.Body.Close()
	recordGatewayCall(row.ID, resp.StatusCode == http.StatusOK)
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) > limit || resp.StatusCode >= 300 && resp.StatusCode < 400 {
		c.Status(502)
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", "attachment")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), bytes.ReplaceAll(data, []byte(key), []byte(gatewayMarker)))
}

// recordGatewayCall counts forwarded calls; only an upstream 200 counts as success.
func recordGatewayCall(id string, success bool) {
	column := "failure_count"
	if success {
		column = "success_count"
	}
	database.GetDB().Model(&models.GatewayAPI{}).Where("id = ?", id).UpdateColumn(column, gorm.Expr(column+" + 1"))
}

func replaceParams(params url.Values, key string) bool {
	found := false
	for _, values := range params {
		for i, value := range values {
			if value == gatewayMarker {
				values[i] = key
				found = true
			}
		}
	}
	return found
}
