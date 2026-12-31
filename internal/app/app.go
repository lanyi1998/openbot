package app

import (
	"context"
	"os"
	"strings"

	"project/internal/bots"
	"project/internal/channels"
	"project/internal/channels/telegram"
	"project/internal/channels/weixin"
	"project/internal/config"
	"project/internal/controllers"
	"project/internal/database"
	"project/internal/llm"
	"project/internal/mcpregistry"
	"project/internal/router"
	"project/internal/seed"
	"project/internal/skills"
	"project/pkg/logger"

	"github.com/gin-gonic/gin"
	"github.com/moby/moby/client"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Run 组装依赖并启动应用
func Run() {
	cfg := LoadConfig()
	initLogger(cfg.Log.Level)
	defer logger.Logger.Sync()
	connectDatabase()
	if err := skills.InstallHimalaya(); err != nil {
		logger.Logger.Warn("Failed to install Himalaya Skill", zap.Error(err))
	}
	logger.Logger.Info("Config loaded",
		zap.String("env", config.GetEnv()),
		zap.Int("server_port", cfg.Server.Port),
		zap.String("log_level", cfg.Log.Level),
		zap.String("database_type", cfg.Database.Type),
	)

	dockerClient, err := client.New(client.WithHost("unix:///var/run/docker.sock"))
	if err != nil {
		logger.Logger.Fatal("Failed to initialize Docker client", zap.Error(err))
	}
	defer dockerClient.Close()
	hostMode := !runningInContainer()
	if hostMode && (cfg.Server.Host == "127.0.0.1" || cfg.Server.Host == "localhost") {
		cfg.Server.Host = "0.0.0.0"
		logger.Logger.Info("Host runtime mode binds the server on all interfaces so Bot containers can connect")
	}
	logger.Logger.Info("Runtime mode selected",
		zap.Bool("host_mode", hostMode),
		zap.String("control_container", cfg.BotRuntime.ControlContainer),
	)
	imageBuildRoot := "bot-build"
	if _, err := os.Stat(imageBuildRoot); os.IsNotExist(err) {
		if _, err := os.Stat("Dockerfile.bot"); err == nil {
			imageBuildRoot = "."
		} else {
			imageBuildRoot = ""
		}
	}
	scheduler := bots.NewScheduler(bots.Store{DB: database.GetDB()}, llm.Client{DB: database.GetDB(), Config: cfg}, &bots.DockerRuntime{
		Client: dockerClient, ControlContainer: cfg.BotRuntime.ControlContainer, HostMode: hostMode, Image: cfg.BotRuntime.Image, Port: cfg.Server.Port, MemoryMB: cfg.BotRuntime.MemoryMB, ImageBuildRoot: imageBuildRoot,
	}, cfg.BotRuntime.MaxWorkers)
	if cfg.BotRuntime.MaxUserWorkers > 0 {
		scheduler.MaxUserWorkers = cfg.BotRuntime.MaxUserWorkers
	} else {
		scheduler.MaxUserWorkers = 4
	}
	scheduler.MCP = &mcpregistry.Registry{DB: database.GetDB(), MasterKey: cfg.Jwt.Secret}
	scheduler.Start()
	defer scheduler.Close()
	manager := channels.New(database.GetDB(), cfg.Jwt.Secret, scheduler.Wake, scheduler.Files, map[string]channels.Plugin{"weixin": weixin.New(), "telegram": telegram.New()})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); manager.Run(ctx) }()
	defer func() { cancel(); <-done }()
	router.Run(buildRouter(cfg, scheduler, manager), func() {
		cancel()
		scheduler.Close()
	})
}

// buildRouter 组装依赖并返回路由引擎
func buildRouter(cfg *config.Config, scheduler *bots.Scheduler, manager *channels.Manager) *gin.Engine {
	ct := controllers.New()
	ct.BotScheduler = scheduler
	ct.Channels = manager
	ct.Files = scheduler.Files
	return router.Setup(ct)
}

func LoadConfig() *config.Config {
	cfg, err := config.Load()
	if err != nil {
		panic("Failed to load config: " + err.Error())
	}
	return cfg
}

func initLogger(level string) {
	logMode := logger.DebugMode
	if config.GetEnv() != "dev" {
		logMode = logger.ReleaseMode
	}
	logger.InitializeLogger(logMode, logLevel(level))
}

func logLevel(level string) zapcore.Level {
	switch level {
	case "debug":
		return zapcore.DebugLevel
	case "warn":
		return zapcore.WarnLevel
	case "error":
		return zapcore.ErrorLevel
	default:
		return zapcore.InfoLevel
	}
}

func connectDatabase() {
	if err := database.Connect(); err != nil {
		logger.Logger.Fatal("Failed to connect database", zap.Error(err))
	}
	logger.Logger.Info("Database connected successfully")

	if !shouldInitTestData() {
		return
	}
	if err := seed.InitTestData(); err != nil {
		logger.Logger.Fatal("Failed to initialize test data", zap.Error(err))
	}
	logger.Logger.Info("Test data initialized successfully")
}

func shouldInitTestData() bool {
	return config.GetEnv() == "dev"
}

func runningInContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		text := string(data)
		return strings.Contains(text, "docker") || strings.Contains(text, "kubepods") || strings.Contains(text, "containerd")
	}
	return false
}
