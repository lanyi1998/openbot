package middleware

import (
	"net/http"
	"strings"

	"project/internal/config"
	"project/internal/repositories"
	"project/pkg/jwt"

	"github.com/gin-gonic/gin"
)

// BotUser authenticates the JSON API using the existing account login token.
func BotUser(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	id, err := jwt.ParseUserToken(token, config.GlobalConfig.Jwt.Secret)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	user, err := repositories.NewUserRepository().GetByID(uint(id))
	if err != nil || user.IsDelete {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Set("user_id", id)
	c.Next()
}
