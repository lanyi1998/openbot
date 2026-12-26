package router

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"project/internal/config"
	"project/internal/controllers"
	"project/internal/database"
	"project/internal/middleware"
	"project/pkg/logger"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// Setup 装配路由并返回 Gin 引擎，依赖由调用方（internal/app）注入
func Setup(c *controllers.Ctx) *gin.Engine {
	r := gin.New()
	// Gateway query parameters can contain the caller's placeholder credential.
	r.Use(gin.LoggerWithConfig(gin.LoggerConfig{Skip: func(c *gin.Context) bool {
		return strings.HasPrefix(c.Request.URL.Path, "/api/v1/internal/apis/")
	}}), gin.Recovery())
	r.Use(middleware.APICORS(config.GlobalConfig.CORS.AllowedOrigins))
	static(r)

	api := r.Group("/api")
	apiV1 := api.Group("/v1")

	admin := apiV1.Group("/admin")
	admin.POST("/login", c.AdminLogin)
	adminAuth := admin.Group("", middleware.AdminAuth)
	adminAuth.POST("/session/renew", c.RenewAdminSession)
	adminAuth.GET("/overview", c.AdminOverview)
	adminAuth.GET("/users", c.AdminUsers)
	adminAuth.POST("/users", c.AdminCreateUser)
	adminAuth.GET("/users/:userID", c.AdminUserDetail)
	adminAuth.PUT("/users/:userID", c.AdminUpdateUser)
	adminAuth.DELETE("/users/:userID", c.AdminDeleteUser)
	adminAuth.GET("/llm/models", c.AdminLLMList)
	adminAuth.POST("/llm/models", c.AdminLLMSave)
	adminAuth.PUT("/llm/models/:id", c.AdminLLMSave)
	adminAuth.DELETE("/llm/models/:id", c.AdminLLMDelete)
	adminAuth.POST("/llm/models/test", c.AdminLLMTest)
	adminAuth.POST("/llm/models/fetch", c.AdminLLMFetchModels)
	adminAuth.GET("/mcp", c.AdminMCPList)
	adminAuth.GET("/apis", c.AdminAPIList)
	adminAuth.PUT("/apis", c.AdminAPISave)
	adminAuth.POST("/apis/:id/skills/generate", c.AdminSkillGenerate)
	adminAuth.DELETE("/apis/:id", c.AdminAPIDelete)
	adminAuth.PUT("/mcp", c.AdminMCPSave)
	adminAuth.POST("/mcp/test", c.AdminMCPTest)
	adminAuth.DELETE("/mcp/:id", c.AdminMCPDelete)
	adminAuth.POST("/mcp/discover", c.AdminMCPDiscover)
	adminAuth.GET("/runtime", c.AdminRuntime)
	adminAuth.POST("/runtime/clear", c.AdminClearRuntime)
	adminAuth.POST("/password", c.AdminChangePassword)
	adminAuth.GET("/skills", c.AdminSkillList)
	adminAuth.GET("/skills/:name", c.AdminSkillGet)
	adminAuth.PUT("/skills/:name", c.AdminSkillSave)
	adminAuth.PUT("/skills/:name/enabled", c.AdminSkillSetEnabled)
	adminAuth.DELETE("/skills/:name", c.AdminSkillDelete)
	adminAuth.POST("/skills/upload", c.AdminSkillUpload)
	adminAuth.POST("/skills/generate", c.AdminSkillGenerate)

	// public api route
	apiV1.Any("/ping", c.Ping)
	apiV1.POST("/login", c.Login)
	apiV1.POST("/session/renew", middleware.BotUser, c.RenewSession)
	registerStripeWebhook(apiV1, c)
	profile := apiV1.Group("/profile", middleware.BotUser)
	profile.GET("", c.Profile)
	profile.PUT("", c.SaveProfile)
	profile.POST("/llms/test", c.TestProfileLLM)
	profile.POST("/llms/models", c.FetchProfileLLMModels)
	profile.POST("/clear", c.ClearWorkspace)
	registerBotRoutes(apiV1, c)
	registerGroupRoutes(apiV1, c)
	registerShareRoutes(apiV1, c)

	r.NoRoute(func(c *gin.Context) {
		c.JSON(http.StatusNotFound, controllers.Response{Code: http.StatusNotFound, Msg: "Not found"})
	})

	return r
}

func registerStripeWebhook(apiV1 *gin.RouterGroup, c *controllers.Ctx) {
	apiV1.POST("/stripe/webhook", c.StripeWebhook)
}

func Close() error {
	return database.Close()
}

// Run 启动服务器
func Run(r *gin.Engine, beforeShutdown func()) {
	addr := fmt.Sprintf("%s:%d", config.GlobalConfig.Server.Host, config.GlobalConfig.Server.Port)
	logger.Logger.Info("Server starting", zap.String("addr", addr))
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Logger.Fatal("listen failed", zap.String("addr", addr), zap.Error(err))
		}
	}()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Logger.Info("Shutdown Server ...")
	beforeShutdown()
	// 创建 5 秒超时的 Context
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		logger.Logger.Warn("Server Shutdown Failed: ", zap.Error(err))
	}
	err := Close()
	if err != nil {
		logger.Logger.Info("close error:",
			zap.Error(err))
	}
	logger.Logger.Info("Server exiting")
}
