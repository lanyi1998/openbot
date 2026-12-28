package middleware

import (
	"net/http"
	"strings"
	"time"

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
	claims, err := jwt.ParseUserClaims(token, config.GlobalConfig.Jwt.Secret)
	if err != nil {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	users := repositories.NewUserRepository()
	user, err := users.GetByID(uint(claims.UserID))
	if err != nil || user.IsDelete {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"code": 401, "msg": "Authentication required"})
		return
	}
	if zone := c.GetHeader("X-Time-Zone"); c.Request.Method == http.MethodPost && zone != "" && zone != user.TimeZone && len(zone) <= 64 && zone != "Local" {
		if _, err := time.LoadLocation(zone); err == nil {
			if err := users.UpdateTimeZone(user.ID, zone); err != nil {
				c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"code": 500, "msg": "Unable to save time zone"})
				return
			}
		}
	}
	c.Header("Cache-Control", "private, no-store")
	c.Set("user_id", claims.UserID)
	c.Set("token_expires_at", claims.ExpiresAt.Time)
	c.Next()
}
