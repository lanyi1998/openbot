package router

import (
	"project/internal/controllers"
	"project/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerShareRoutes(api *gin.RouterGroup, ct *controllers.Ctx) {
	auth := api.Group("/shares", middleware.BotUser)
	auth.GET("", ct.ShareList)
	auth.POST("", ct.ShareCreate)
	auth.DELETE("/:shareID", ct.ShareDelete)

	api.GET("/shares/:token", ct.ShareGet)
	api.GET("/shares/:token/messages", ct.ShareMessages)
	api.GET("/shares/:token/attachments/:attachmentID", ct.ShareAttachment)
	api.GET("/shares/:token/stream", ct.ShareStream)
}
