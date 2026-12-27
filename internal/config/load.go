package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"reflect"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/spf13/viper"
)

// GetEnv 获取当前环境，默认为 dev
func GetEnv() string {
	env := os.Getenv("APP_ENV")
	if env == "" {
		env = "dev"
	}
	return env
}

// Load 加载配置文件，支持根据环境加载不同配置
func Load() (*Config, error) {
	env := GetEnv()
	v := viper.New()
	v.SetConfigName("base")
	v.SetConfigType("yaml")
	v.AddConfigPath("./configs")
	v.AutomaticEnv()      // 开启自动从环境变量读取
	v.SetEnvPrefix("APP") // 设置环境变量前缀，如 APP_PORT
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	if err := v.ReadInConfig(); err != nil {
		return nil, err
	}
	if err := mergeEnvConfig(v, env); err != nil {
		return nil, err
	}
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, err
	}
	if err := validateConfig(&cfg); err != nil {
		return nil, err
	}

	GlobalConfig = &cfg
	return &cfg, nil
}

func mergeEnvConfig(v *viper.Viper, env string) error {
	v.SetConfigName(env)
	err := v.MergeInConfig()
	var missing viper.ConfigFileNotFoundError
	if env == "dev" && errors.As(err, &missing) {
		return nil
	}
	return err
}

func validateConfig(cfg *Config) error {
	if strings.TrimSpace(cfg.Jwt.Secret) == "" {
		return errors.New("invalid config: jwt.secret is required (generate one with: openssl rand -base64 48)")
	}
	validate := validator.New(validator.WithRequiredStructEnabled())
	validate.RegisterTagNameFunc(mapstructureTagName)
	validate.RegisterStructValidation(validateDatabaseConfig, DatabaseConfig{})
	if err := validate.Struct(cfg); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	return validateCORSConfig(cfg.CORS)
}

func validateCORSConfig(cfg CORSConfig) error {
	for _, origin := range cfg.AllowedOrigins {
		if origin == "capacitor://localhost" {
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" ||
			parsed.User != nil || origin != parsed.Scheme+"://"+parsed.Host || strings.Contains(origin, "*") {
			return fmt.Errorf("invalid config: cors.allowed_origins requires explicit HTTP or HTTPS origins without paths or capacitor://localhost: %q", origin)
		}
	}
	return nil
}

func mapstructureTagName(field reflect.StructField) string {
	name := strings.SplitN(field.Tag.Get("mapstructure"), ",", 2)[0]
	if name == "-" {
		return ""
	}
	return name
}

func validateDatabaseConfig(sl validator.StructLevel) {
	cfg := sl.Current().Interface().(DatabaseConfig)
	if cfg.Type != "postgres" {
		return
	}
	if cfg.Host == "" {
		sl.ReportError(cfg.Host, "Host", "host", "required_postgres", "")
	}
	if cfg.Port == 0 {
		sl.ReportError(cfg.Port, "Port", "port", "required_postgres", "")
	}
	if cfg.User == "" {
		sl.ReportError(cfg.User, "User", "user", "required_postgres", "")
	}
}
