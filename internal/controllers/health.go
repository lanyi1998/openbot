package controllers

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Ping 处理 GET /ping 请求
func (ct *Ctx) Ping(c *gin.Context) {
	c.JSON(http.StatusOK, Response{
		Code: http.StatusOK,
		Msg:  "pong",
	})
}
