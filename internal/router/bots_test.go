package router

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"project/internal/config"
	"project/internal/database"
	"project/internal/models"
	"project/pkg/jwt"

	"github.com/gin-gonic/gin"
)

func TestUserSessionRenewal(t *testing.T) {
	r := testRouter(t)
	user := models.User{Username: "renew", Email: "renew@example.invalid"}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	config.GlobalConfig.Jwt.Expiration = 30 * 86400
	secret := config.GlobalConfig.Jwt.Secret
	for _, tc := range []struct {
		name    string
		seconds int64
		status  int
		renew   bool
	}{
		{"expired", -60, 401, false},
		{"outside window", 8 * 86400, 200, false},
		{"inside window", 6 * 86400, 200, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			token, err := jwt.GenerateToken(user.ID, secret, tc.seconds)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v1/session/renew", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			var response struct {
				Data struct {
					Token string `json:"token"`
				} `json:"data"`
			}
			if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &response) != nil || (response.Data.Token != "") != tc.renew {
				t.Fatalf("status %d, expected %d, renewed %v", w.Code, tc.status, response.Data.Token != "")
			}
			if tc.renew {
				claims, err := jwt.ParseUserClaims(response.Data.Token, secret)
				if err != nil || claims.UserID != user.ID || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != 30*24*time.Hour {
					t.Fatal("expected a 30-day token for the authenticated user")
				}
			}
		})
	}
}

func TestBotAPIRequiresOwnership(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	users := []models.User{{Username: "a", Email: "a@example.invalid"}, {Username: "b", Email: "b@example.invalid"}}
	for i := range users {
		if err := database.DB.Create(&users[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	tokens := []string{}
	for _, user := range users {
		token, err := jwt.GenerateToken(user.ID, config.GlobalConfig.Jwt.Secret, 600)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, token)
	}
	request := func(method, path, body, token string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}
	if w := request(http.MethodPost, "/api/v1/bots", `{"name":"A"}`, ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous request: %d", w.Code)
	}
	w := request(http.MethodPost, "/api/v1/bots", `{"name":"A","description":"private"}`, tokens[0])
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var response struct {
		Data models.Bot `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Data.ID == "" {
		t.Fatal("missing bot ID")
	}
	path := "/api/v1/bots/" + response.Data.ID
	for _, route := range []string{path, path + "/messages", path + "/runs", path + "/memories", path + "/routines"} {
		if w := request(http.MethodGet, route, "", tokens[1]); w.Code != http.StatusNotFound {
			t.Fatalf("cross-tenant %s: %d", route, w.Code)
		}
	}
	if w := request(http.MethodPost, path+"/messages", `{"content":"hello"}`, tokens[0]); w.Code != http.StatusOK {
		t.Fatalf("enqueue: %d", w.Code)
	}
	if w := request(http.MethodGet, path+"/messages", "", tokens[0]); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "hello") {
		t.Fatalf("timeline: %d %s", w.Code, w.Body.String())
	}
}

func adminRequest(t *testing.T, r *gin.Engine, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	token, err := jwt.GenerateAdminToken(config.GlobalConfig.Jwt.Secret, 600)
	if err != nil {
		t.Fatal(err)
	}
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		payload, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(payload)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestDashboardLLMDoesNotExposeKey(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, r, http.MethodGet, "/api/v1/admin/llm/models", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"data":[]`) {
		t.Fatalf("initial gateway models: %d %s", w.Code, w.Body.String())
	}
	const secret = "unit-test-private-key"
	w = adminRequest(t, r, http.MethodPost, "/api/v1/admin/llm/models", map[string]any{
		"name": "Test Model", "apiFormat": "openai", "baseUrl": "https://example.invalid/v1", "model": "test", "apiKey": secret,
		"contextChars": 512000, "enableTools": true, "enableVision": true, "enabled": true, "isDefault": false,
	})
	if w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	var settings models.LLMSettings
	if err := database.DB.First(&settings).Error; err != nil || settings.Secret == "" || strings.Contains(settings.Secret, secret) {
		t.Fatal("key not encrypted")
	}
	if settings.ContextChars != 512000 || settings.Name != "Test Model" || !settings.IsDefault {
		t.Fatalf("unexpected saved model: %+v", settings)
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/llm/models", nil)
	if strings.Contains(w.Body.String(), secret) || !strings.Contains(w.Body.String(), `"hasKey":true`) || !strings.Contains(w.Body.String(), `"isDefault":true`) {
		t.Fatalf("unexpected key display: %s", w.Body.String())
	}
}
func TestDashboardMCPServicesAreShared(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	const endpoint = "https://example.invalid/mcp"
	const token = "test-shared-token"
	post := func(body map[string]any) *httptest.ResponseRecorder {
		return adminRequest(t, r, http.MethodPut, "/api/v1/admin/mcp", body)
	}
	if w := post(map[string]any{"name": "Shared", "endpoint": endpoint, "allowedTools": "lookup", "enabled": true, "token": token}); w.Code != http.StatusOK {
		t.Fatalf("save shared MCP: %d %s", w.Code, w.Body.String())
	}
	var shared models.MCPServer
	if err := database.DB.First(&shared, "name = ?", "Shared").Error; err != nil || shared.Secret == "" || strings.Contains(shared.Secret, token) {
		t.Fatalf("shared MCP not saved with encrypted credential: %v", err)
	}
	w := adminRequest(t, r, http.MethodGet, "/api/v1/admin/mcp", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Shared") || strings.Contains(w.Body.String(), token) {
		t.Fatalf("unexpected MCP list: %d %s", w.Code, w.Body.String())
	}
	for _, unexpected := range []string{`"userId"`, `"botId"`} {
		if strings.Contains(w.Body.String(), unexpected) {
			t.Fatalf("unexpected MCP scope control %q", unexpected)
		}
	}
	if w := post(map[string]any{"id": shared.ID, "name": "Renamed", "endpoint": endpoint, "allowedTools": "lookup", "enabled": true}); w.Code != http.StatusOK {
		t.Fatalf("edit existing MCP: %d %s", w.Code, w.Body.String())
	}
	var saved models.MCPServer
	if err := database.DB.First(&saved, "id = ?", shared.ID).Error; err != nil || saved.Name != "Renamed" || saved.Secret != shared.Secret {
		t.Fatal("existing shared service or credential was not preserved")
	}
}

func TestDashboardCreatesAccountForChatLogin(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, r, http.MethodPost, "/api/v1/admin/users", map[string]any{"username": "teamuser", "password": "example-password", "nickname": "Team"})
	if w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/login", strings.NewReader(`{"login":"teamuser","password":"example-password"}`))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var login struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &login) != nil || login.Data.Token == "" {
		t.Fatal("administrator-created user cannot log in")
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/bots", nil)
	req.Header.Set("Authorization", "Bearer "+login.Data.Token)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"data":[]`) {
		t.Fatalf("new user workspace: %d %s", w.Code, w.Body.String())
	}
}

func TestChatClientStaticMount(t *testing.T) {
	r := testRouter(t)
	for route, expected := range map[string]string{
		"/":               `<div id="root"></div>`,
		"/admin/":         `<div id="root"></div>`,
		"/admin/users/12": `<div id="root"></div>`,
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, route, nil))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), expected) {
			t.Fatalf("static %s: %d %s", route, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/missing", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("unexpected API 404 status: %d", w.Code)
	}
}

func TestChatAttachmentUploadPreviewAndDownload(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	users := []models.User{{Username: "attachment-owner", Email: "attach-owner@test.invalid"}, {Username: "attachment-other", Email: "attach-other@test.invalid"}}
	for i := range users {
		if err := database.DB.Create(&users[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	owner, err := jwt.GenerateToken(users[0].ID, config.GlobalConfig.Jwt.Secret, 600)
	if err != nil {
		t.Fatal(err)
	}
	other, err := jwt.GenerateToken(users[1].ID, config.GlobalConfig.Jwt.Secret, 600)
	if err != nil {
		t.Fatal(err)
	}
	bots := []models.Bot{{ID: "first-bot", Name: "First", UserID: users[0].ID}, {ID: "second-bot", Name: "Second", UserID: users[0].ID}, {ID: "other-bot", Name: "Other", UserID: users[1].ID}}
	for i := range bots {
		if err := database.DB.Create(&bots[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	var pngBytes bytes.Buffer
	if err := png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	multipartWriter := multipart.NewWriter(&body)
	for _, file := range []struct {
		name string
		data []byte
	}{{"note.txt", []byte("attachment content")}, {"picture.png", pngBytes.Bytes()}} {
		part, err := multipartWriter.CreateFormFile("files", file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write(file.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := multipartWriter.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/bots/first-bot/messages", &body)
	request.Header.Set("Authorization", "Bearer "+owner)
	request.Header.Set("Content-Type", multipartWriter.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, request)
	if w.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", w.Code, w.Body.String())
	}
	request = httptest.NewRequest(http.MethodGet, "/api/v1/bots/first-bot/messages", nil)
	request.Header.Set("Authorization", "Bearer "+owner)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, request)
	var timeline struct {
		Data []models.BotMessage `json:"data"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &timeline) != nil || len(timeline.Data) != 1 || len(timeline.Data[0].Attachments) != 2 {
		t.Fatalf("timeline: %d %s", w.Code, w.Body.String())
	}
	files := timeline.Data[0].Attachments
	if files[0].Name != "note.txt" || files[1].Name != "picture.png" || files[1].ContentType != "image/png" {
		t.Fatalf("file metadata: %+v", files)
	}
	for _, test := range []struct {
		bot, token, id, query string
		code                  int
		body                  []byte
		contentType           string
	}{
		{"first-bot", owner, files[0].ID, "", http.StatusOK, []byte("attachment content"), "application/octet-stream"},
		{"first-bot", owner, files[1].ID, "?inline=1", http.StatusOK, pngBytes.Bytes(), "image/png"},
		{"first-bot", owner, files[0].ID, "?inline=1", http.StatusOK, []byte("attachment content"), "application/octet-stream"},
		{"first-bot", other, files[0].ID, "", http.StatusNotFound, nil, ""},
		{"second-bot", owner, files[0].ID, "", http.StatusNotFound, nil, ""},
		{"other-bot", other, files[0].ID, "", http.StatusNotFound, nil, ""},
		{"first-bot", "", files[0].ID, "", http.StatusUnauthorized, nil, ""},
	} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/bots/"+test.bot+"/attachments/"+test.id+test.query, nil)
		if test.token != "" {
			request.Header.Set("Authorization", "Bearer "+test.token)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, request)
		if w.Code != test.code {
			t.Fatalf("download %s: %d expected %d", test.bot, w.Code, test.code)
		}
		if test.code == http.StatusOK && (w.Header().Get("Content-Type") != test.contentType || !bytes.Equal(w.Body.Bytes(), test.body)) {
			t.Fatal("download contents or type changed")
		}
	}
}

func TestAttachmentUploadFailureRemovesStagedFiles(t *testing.T) {
	r := testRouter(t)
	t.Chdir(t.TempDir())
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	user := models.User{Username: "rollback", Email: "rollback@test.invalid"}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot := models.Bot{ID: "rollback-bot", UserID: user.ID, Name: "Rollback"}
	if err := database.DB.Create(&bot).Error; err != nil {
		t.Fatal(err)
	}
	token, err := jwt.GenerateToken(user.ID, config.GlobalConfig.Jwt.Secret, 600)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for _, name := range []string{"first.txt", ".env"} {
		part, err := writer.CreateFormFile("files", name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := part.Write([]byte("synthetic bytes only")); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/bots/"+bot.ID+"/messages", &body)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected upload rejection: %d", w.Code)
	}
	prefix := filepath.Join("data", "files", "bots", strconv.FormatUint(user.ID, 10), bot.ID, "attachments")
	entries, err := os.ReadDir(prefix)
	if err != nil || len(entries) != 0 {
		t.Fatalf("staged bytes remained: %v %v", entries, err)
	}
	var count int64
	if err := database.DB.Model(&models.BotMessage{}).Where("bot_id = ?", bot.ID).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("partial message was committed")
	}
}

func TestDashboardUserDetailShowsBotUsage(t *testing.T) {
	r := testRouter(t)
	user := models.User{ID: 101, Username: "usage-user", Email: "usage@example.invalid"}
	if err := database.DB.Create(&user).Error; err != nil {
		t.Fatal(err)
	}
	bot := models.Bot{ID: "usage-bot", UserID: 101, Name: "Usage Bot"}
	if err := database.DB.Create(&bot).Error; err != nil {
		t.Fatal(err)
	}
	second := models.Bot{ID: "second-usage-bot", UserID: user.ID, Name: "Second Bot"}
	if err := database.DB.Create(&second).Error; err != nil {
		t.Fatal(err)
	}
	for _, run := range []models.BotRun{
		{ID: "run1", UserID: 101, BotID: bot.ID, MessageID: 1, Status: "completed", InputTokens: 12, OutputTokens: 3},
		{ID: "run2", UserID: 101, BotID: bot.ID, MessageID: 2, Status: "completed", InputTokens: 8, OutputTokens: 2},
		{ID: "run3", UserID: 101, BotID: second.ID, MessageID: 3, Status: "queued"},
		{ID: "run4", UserID: 101, BotID: second.ID, MessageID: 4, Status: "running", InputTokens: 21, OutputTokens: 6},
	} {
		if err := database.DB.Create(&run).Error; err != nil {
			t.Fatal(err)
		}
	}
	w := adminRequest(t, r, http.MethodGet, "/api/v1/admin/users?page=1", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"email":"usage@example.invalid"`) || !strings.Contains(w.Body.String(), `"botCount":2`) {
		t.Fatalf("user list: %d %s", w.Code, w.Body.String())
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/users/101", nil)
	detail := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("user detail: %d %s", w.Code, detail)
	}
	for _, expected := range []string{`"email":"usage@example.invalid"`, `"name":"Usage Bot"`, `"name":"Second Bot"`, `"inputTokens":20`, `"outputTokens":5`, `"inputTokens":21`, `"outputTokens":6`, `"queued":1`, `"running":1`} {
		if !strings.Contains(detail, expected) {
			t.Fatalf("user detail missing %q: %s", expected, detail)
		}
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/runtime?status=all", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"checks"`) || !strings.Contains(w.Body.String(), `"runs"`) {
		t.Fatalf("runtime page: %d %s", w.Code, w.Body.String())
	}
}

func TestDashboardRuntimeRunHistory(t *testing.T) {
	r := testRouter(t)
	if err := database.DB.AutoMigrate(models.Models...); err != nil {
		t.Fatal(err)
	}
	bot := models.Bot{ID: "diagnostic-bot", UserID: 101, Name: "Diagnostic Bot"}
	if err := database.DB.Create(&bot).Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 11; i++ {
		started := time.Now().Add(time.Duration(i) * time.Second)
		finished := started.Add(151 * time.Millisecond)
		run := models.BotRun{ID: "failed-run-" + strconv.Itoa(i), UserID: bot.UserID, BotID: bot.ID, MessageID: uint64(i + 1), Status: "failed", Error: "Bot execution did not complete", FailureStage: "Docker control container", FailureDetail: "Container <missing>", CreatedAt: started, StartedAt: &started, FinishedAt: &finished}
		if err := database.DB.Create(&run).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := database.DB.Create(&models.BotRun{ID: "completed-run", UserID: 101, BotID: bot.ID, MessageID: 20, Status: "completed"}).Error; err != nil {
		t.Fatal(err)
	}
	w := adminRequest(t, r, http.MethodGet, "/api/v1/admin/runtime?q=101", nil)
	full := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("runtime: %d %s", w.Code, full)
	}
	for _, expected := range []string{`"total":11`, `"pages":2`, `"failed-run-10"`, `"Docker control container"`, `"Container \u003cmissing\u003e"`, `"claimed":false`, `"duration":"151ms"`} {
		if !strings.Contains(full, expected) {
			t.Fatalf("runtime response missing %q: %s", expected, full)
		}
	}
	if strings.Contains(full, "completed-run") {
		t.Fatal("incorrect failure filter")
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/runtime?q=101&status=failed&page=2", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"page":2`) || !strings.Contains(w.Body.String(), "failed-run-0") {
		t.Fatalf("unexpected history pagination: %d %s", w.Code, w.Body.String())
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/runtime?status=completed&q=Diagnostic", nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "completed-run") || strings.Contains(w.Body.String(), "failed-run-10") {
		t.Fatalf("run status and Bot name filters failed: %d %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/admin/runtime", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("diagnostics exposed without admin authentication: %d", w.Code)
	}
	w = adminRequest(t, r, http.MethodGet, "/api/v1/admin/runtime?page=3", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("unexpected result for invalid page: %d %s", w.Code, w.Body.String())
	}
}
