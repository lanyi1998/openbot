package middleware

import (
	"net/http"
	"strings"

	"project/internal/config"
	"project/internal/database"
	"project/internal/models"
	"project/pkg/jwt"

	"github.com/gin-gonic/gin"
)

// AdminAuth authenticates administrator API requests using a JWT bearer token.
func AdminAuth(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	claims, err := jwt.ParseAdminTokenClaims(token, config.GlobalConfig.Jwt.Secret)
	if !ok || err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	mustChange := claims.MustChangePassword
	if !mustChange {
		var account models.AdminAccount
		err := database.GetDB().Select("must_change_password").First(&account, 1).Error
		if err != nil && c.Request.URL.Path == "/api/v1/admin/session/renew" {
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "无法加载管理员账号"})
			return
		}
		mustChange = account.MustChangePassword
	}
	if mustChange && c.Request.URL.Path != "/api/v1/admin/password" {
		c.Header("Cache-Control", "private, no-store")
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": 403, "msg": "请先修改初始密码"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Set("token_expires_at", claims.ExpiresAt.Time)
	c.Next()
}
