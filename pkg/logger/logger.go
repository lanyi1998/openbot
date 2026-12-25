package logger

import (
	"os"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// Logger 全局日志器，初始化前为 no-op 实现，避免未初始化时 panic
var Logger = zap.NewNop()

const logFilePath = "./logs/info.log"

type Mode int8

const (
	DebugMode Mode = iota
	ReleaseMode
)

func InitializeLogger(mode Mode, level zapcore.Level) {
	if mode == DebugMode {
		Logger = buildDebugLogger(level)
		return
	}

	Logger = buildReleaseLogger(level)
}

func buildDebugLogger(level zapcore.Level) *zap.Logger {
	config := zap.NewDevelopmentConfig()
	config.EncoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	config.EncoderConfig.EncodeLevel = zapcore.CapitalColorLevelEncoder
	config.Level = zap.NewAtomicLevelAt(level)
	logger, _ := config.Build()
	return logger
}

func buildReleaseLogger(level zapcore.Level) *zap.Logger {
	_ = os.MkdirAll("./logs", 0755)

	config := zap.NewProductionEncoderConfig()
	config.EncodeTime = zapcore.ISO8601TimeEncoder

	core := zapcore.NewCore(
		zapcore.NewJSONEncoder(config),
		zapcore.AddSync(newLumberjackLogger()),
		level,
	)

	return zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
}

func newLumberjackLogger() *lumberjack.Logger {
	return &lumberjack.Logger{
		Filename:   logFilePath,
		MaxSize:    10,
		MaxBackups: 5,
		MaxAge:     30,
		Compress:   true,
	}
}
