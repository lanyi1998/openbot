package config

var GlobalConfig *Config

// Config 全局配置结构
type Config struct {
	Server     ServerConfig     `mapstructure:"server" validate:"required"`
	Database   DatabaseConfig   `mapstructure:"database" validate:"required"`
	Jwt        Jwt              `mapstructure:"jwt" validate:"required"`
	CORS       CORSConfig       `mapstructure:"cors"`
	Log        LogConfig        `mapstructure:"log" validate:"required"`
	BotRuntime BotRuntimeConfig `mapstructure:"bot_runtime"`
}

type ServerConfig struct {
	Host string `mapstructure:"host" validate:"required,hostname|ip"`
	Port int    `mapstructure:"port" validate:"required,min=1,max=65535"`
}

type DatabaseConfig struct {
	Host     string `mapstructure:"host" validate:"omitempty,hostname|ip"`
	Port     int    `mapstructure:"port" validate:"omitempty,min=1,max=65535"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	Name     string `mapstructure:"name" validate:"required"`
	Type     string `mapstructure:"type" validate:"required,oneof=sqlite postgres"`
	Level    string `mapstructure:"level" validate:"required,oneof=silent error warn info"`
}

type Jwt struct {
	Secret     string `mapstructure:"secret" validate:"required,min=16"`
	Expiration int64  `mapstructure:"expiration" validate:"required,gt=0"`
}

type CORSConfig struct {
	AllowedOrigins []string `mapstructure:"allowed_origins"`
}

// R2Config is retained for the storage package; it is not part of the server configuration file.
type R2Config struct {
	Enabled         bool   `mapstructure:"enabled"`
	AccountID       string `mapstructure:"account_id"`
	AccessKeyID     string `mapstructure:"access_key_id"`
	SecretAccessKey string `mapstructure:"secret_access_key"`
	Bucket          string `mapstructure:"bucket"`
	Domain          string `mapstructure:"domain"`
}

type LogConfig struct {
	Level string `mapstructure:"level" validate:"required,oneof=debug info warn error"`
}

type BotRuntimeConfig struct {
	ControlContainer string `mapstructure:"control_container"`
	Image            string `mapstructure:"image"`
	MaxWorkers       int    `mapstructure:"max_workers" validate:"omitempty,min=1,max=32"`
	MaxUserWorkers   int    `mapstructure:"max_user_workers" validate:"omitempty,min=1,max=32"`
	MemoryMB         int    `mapstructure:"memory_mb" validate:"omitempty,min=128,max=16384"`
}
