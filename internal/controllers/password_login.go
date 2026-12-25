package controllers

import (
	"errors"
	"net/http"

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
	token, err := jwt.GenerateToken(user.ID, config.GlobalConfig.Jwt.Secret, config.GlobalConfig.Jwt.Expiration)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Response{Code: http.StatusInternalServerError, Msg: "Unable to sign in"})
		return
	}
	c.JSON(http.StatusOK, Response{Code: http.StatusOK, Msg: ResponseSuccess, Data: gin.H{"token": token, "email": user.Email}})
}
