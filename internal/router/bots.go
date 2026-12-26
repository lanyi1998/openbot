package router

import (
	"project/internal/controllers"
	"project/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerBotRoutes(api *gin.RouterGroup, ct *controllers.Ctx) {
	g := api.Group("/bots", middleware.BotUser)
	g.GET("", ct.BotList)
	g.POST("", ct.BotCreate)
	g.GET("/:botID", ct.BotGet)
	g.PUT("/:botID", ct.BotUpdate)
	g.DELETE("/:botID", ct.BotDelete)
	g.GET("/:botID/messages", ct.BotTimeline)
	g.POST("/:botID/messages", ct.BotSend)
	g.POST("/:botID/messages/:messageID/resend", ct.BotResendMessage)
	g.GET("/:botID/files", ct.BotFilesList)
	g.POST("/:botID/files", ct.BotFilesUpload)
	g.GET("/:botID/files/download", ct.BotFilesDownload)
	g.DELETE("/:botID/files", ct.BotFilesDelete)
	g.GET("/:botID/attachments/:attachmentID", ct.BotAttachment)
	g.HEAD("/:botID/attachments/:attachmentID", ct.BotAttachment)
	g.GET("/:botID/runs", ct.BotRuns)
	g.GET("/:botID/runs/:runID", ct.BotRun)
	g.GET("/:botID/runs/:runID/tools", ct.BotRunTools)
	g.GET("/:botID/runs/:runID/stream", ct.BotRunStream)
	g.POST("/:botID/runs/:runID/cancel", ct.BotCancel)
	g.GET("/:botID/llm", ct.BotLLMSettings)
	g.PUT("/:botID/llm", ct.BotLLMSave)
	g.GET("/:botID/memories", ct.BotMemories)
	g.PUT("/:botID/memories", ct.BotRemember)
	g.DELETE("/:botID/memories/:memoryID", ct.BotForget)
	g.GET("/:botID/routines", ct.BotRoutines)
	g.POST("/:botID/routines", ct.BotSaveRoutine)
	g.PUT("/:botID/routines/:routineID", ct.BotSaveRoutine)
	g.DELETE("/:botID/routines/:routineID", ct.BotDeleteRoutine)
	api.POST("/internal/runs/:runID/execute", ct.ExecuteBotRun)
	api.POST("/internal/mcp", ct.BotMCP)
	api.Handle("GET", "/internal/apis/:id/*path", ct.BotAPI)
	api.POST("/internal/apis/:id/*path", ct.BotAPI)
	api.PUT("/internal/apis/:id/*path", ct.BotAPI)
	api.PATCH("/internal/apis/:id/*path", ct.BotAPI)
	api.DELETE("/internal/apis/:id/*path", ct.BotAPI)
	api.GET("/internal/mcp", ct.BotMCP)
	api.DELETE("/internal/mcp", ct.BotMCP)
}
