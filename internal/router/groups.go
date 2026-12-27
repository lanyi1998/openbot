package router

import (
	"project/internal/controllers"
	"project/internal/middleware"

	"github.com/gin-gonic/gin"
)

func registerGroupRoutes(api *gin.RouterGroup, ct *controllers.Ctx) {
	g := api.Group("/groups", middleware.BotUser)
	g.GET("", ct.GroupList)
	g.POST("", ct.GroupCreate)
	g.GET("/:groupID", ct.GroupGet)
	g.PUT("/:groupID", ct.GroupUpdate)
	g.DELETE("/:groupID", ct.GroupDelete)
	g.GET("/:groupID/messages", ct.GroupMessages)
	g.POST("/:groupID/messages", ct.GroupSend)
	g.GET("/:groupID/attachments/:attachmentID", ct.GroupAttachment)
	g.HEAD("/:groupID/attachments/:attachmentID", ct.GroupAttachment)
	g.GET("/:groupID/routines", ct.GroupRoutines)
	g.POST("/:groupID/routines", ct.GroupSaveRoutine)
	g.PUT("/:groupID/routines/:routineID", ct.GroupSaveRoutine)
	g.DELETE("/:groupID/routines/:routineID", ct.GroupDeleteRoutine)
	g.GET("/:groupID/files", ct.GroupFilesList)
	g.POST("/:groupID/files", ct.GroupFilesUpload)
	g.PUT("/:groupID/files", ct.GroupFilesSave)
	g.GET("/:groupID/files/download", ct.GroupFilesDownload)
	g.DELETE("/:groupID/files", ct.GroupFilesDelete)
	g.GET("/:groupID/runs", ct.GroupRuns)
	g.GET("/:groupID/runs/:runID/stream", ct.GroupRunStream)
	g.POST("/:groupID/runs/:runID/cancel", ct.GroupCancel)
	api.POST("/internal/group-turns/:turnID/execute", ct.ExecuteGroupTurn)
	for _, method := range []string{"OPTIONS", "PROPFIND", "GET", "HEAD", "PUT", "DELETE"} {
		api.Handle(method, "/internal/group-turns/:turnID/files/*filepath", ct.GroupDAV)
	}
}
