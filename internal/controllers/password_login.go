package controllers

import (
	"errors"
	"net/http"
	"time"

	"project/internal/config"
	"project/internal/userauth"
	"project/pkg/jwt"

	"github.com/gin-gonic/gin"
)

func (ct *Ctx) Login(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var request struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, Response{Code: http.StatusBadRequest, Msg: "Invalid request"})
		return
	}
	user, err := userauth.Authenticate(request.Login, request.Password)
	if err != nil {
		status := http.StatusInternalServerError
		message := "Unable to sign in"
		if errors.Is(err, userauth.ErrInvalidCredentials) {
			status = http.StatusUnauthorized
			message = "Invalid account or password"
		}
		c.JSON(status, Response{Code: status, Msg: message})
		return
	}
	issueSession(c, user.ID, gin.H{"email": user.Email})
}

func (ct *Ctx) RenewSession(c *gin.Context) {
	if shouldRenewSession(c) {
		issueSession(c, c.GetUint64("user_id"), gin.H{})
	}
}

func shouldRenewSession(c *gin.Context) bool {
	remaining := time.Until(c.GetTime("token_expires_at"))
	if remaining <= 0 {
		c.JSON(http.StatusUnauthorized, Response{Code: http.StatusUnauthorized, Msg: "Authentication required"})
		return false
	}
	if remaining >= 7*24*time.Hour {
		c.JSON(http.StatusOK, Response{Code: http.StatusOK, Msg: ResponseSuccess, Data: gin.H{}})
		return false
	}
	return true
}

func issueSession(c *gin.Context, userID uint64, data gin.H) {
	token, err := jwt.GenerateToken(userID, config.GlobalConfig.Jwt.Secret, config.GlobalConfig.Jwt.Expiration)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Response{Code: http.StatusInternalServerError, Msg: "Unable to sign in"})
		return
	}
	data["token"] = token
	c.JSON(http.StatusOK, Response{Code: http.StatusOK, Msg: ResponseSuccess, Data: data})
}
