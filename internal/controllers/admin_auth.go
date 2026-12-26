package controllers

import (
	"net/http"
	"strings"

	"project/internal/config"
	"project/internal/database"
	"project/internal/models"
	"project/pkg/jwt"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func adminJSON(c *gin.Context, data any) {
	c.JSON(http.StatusOK, Response{Code: http.StatusOK, Msg: ResponseSuccess, Data: data})
}

func adminFail(c *gin.Context, status int, msg string) {
	c.JSON(status, Response{Code: status, Msg: msg})
}

func (ct *Ctx) AdminLogin(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	var account models.AdminAccount
	err := database.GetDB().Where("username = ?", strings.TrimSpace(request.Username)).First(&account).Error
	if err != nil || bcrypt.CompareHashAndPassword([]byte(account.Password), []byte(request.Password)) != nil {
		adminFail(c, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	mustChange := account.MustChangePassword
	if !mustChange && bcrypt.CompareHashAndPassword([]byte(account.Password), []byte("openbot")) == nil {
		mustChange = true
		if err := database.GetDB().Model(&models.AdminAccount{}).Where("id = ?", account.ID).Update("must_change_password", true).Error; err != nil {
			adminFail(c, http.StatusInternalServerError, "登录失败，请稍后重试")
			return
		}
	}
	issueAdminSession(c, mustChange)
}

func (ct *Ctx) RenewAdminSession(c *gin.Context) {
	if shouldRenewSession(c) {
		// AdminAuth has already checked the token and the account's password-change flag.
		issueAdminSession(c, false)
	}
}

func issueAdminSession(c *gin.Context, mustChange bool) {
	token, err := jwt.GenerateAdminTokenWithMustChange(config.GlobalConfig.Jwt.Secret, config.GlobalConfig.Jwt.Expiration, mustChange)
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}
	adminJSON(c, gin.H{"token": token, "mustChangePassword": mustChange})
}

func (ct *Ctx) AdminChangePassword(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10)
	var request struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		adminFail(c, http.StatusBadRequest, "请求格式不正确")
		return
	}
	if len(request.NewPassword) < 6 || len(request.NewPassword) > 72 {
		adminFail(c, http.StatusBadRequest, "新密码长度需为 6–72 字节")
		return
	}
	var account models.AdminAccount
	if err := database.GetDB().First(&account, 1).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "无法加载管理员账号")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(account.Password), []byte(request.CurrentPassword)) != nil {
		adminFail(c, http.StatusBadRequest, "当前密码不正确")
		return
	}
	if request.NewPassword == request.CurrentPassword {
		adminFail(c, http.StatusBadRequest, "新密码不能与当前密码相同")
		return
	}
	if request.NewPassword == "openbot" {
		adminFail(c, http.StatusBadRequest, "新密码不能使用默认密码")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(request.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		adminFail(c, http.StatusInternalServerError, "修改密码失败")
		return
	}
	if err := database.GetDB().Model(&models.AdminAccount{}).Where("id = ?", account.ID).Updates(map[string]any{"password": string(hash), "must_change_password": false}).Error; err != nil {
		adminFail(c, http.StatusInternalServerError, "修改密码失败")
		return
	}
	adminJSON(c, gin.H{"ok": true})
}
