package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestMergeEnvConfigAllowsMissingDev(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	v.AddConfigPath(t.TempDir())
	if err := mergeEnvConfig(v, "dev"); err != nil {
		t.Fatalf("missing dev override should be optional: %v", err)
	}
	if err := mergeEnvConfig(v, "prod"); err == nil {
		t.Fatal("missing production config should still fail")
	}
}

func TestMergeEnvConfigReadsDevOverride(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dev.yaml"), []byte("server:\n  host: local.example\n"), 0644); err != nil {
		t.Fatal(err)
	}
	v := viper.New()
	v.SetConfigType("yaml")
	v.AddConfigPath(dir)
	if err := mergeEnvConfig(v, "dev"); err != nil {
		t.Fatal(err)
	}
	if got := v.GetString("server.host"); got != "local.example" {
		t.Fatalf("unexpected host: %q", got)
	}
}

func TestLoadCORSAllowedOrigins(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	if err := v.ReadConfig(strings.NewReader("cors:\n  allowed_origins:\n    - https://frontend.example\n")); err != nil {
		t.Fatal(err)
	}
	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		t.Fatal(err)
	}
	if len(cfg.CORS.AllowedOrigins) != 1 || cfg.CORS.AllowedOrigins[0] != "https://frontend.example" {
		t.Fatalf("unexpected CORS configuration: %v", cfg.CORS.AllowedOrigins)
	}
}

func TestValidateCORSOrigins(t *testing.T) {
	if err := validateCORSConfig(CORSConfig{AllowedOrigins: []string{"https://frontend.example", "http://localhost:5173", "capacitor://localhost"}}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"*", "null", "capacitor://other", "frontend.example", "https://*.example", "https://frontend.example/", "https://frontend.example/path", "https://frontend.example?query=1", "https://user@frontend.example"} {
		if err := validateCORSConfig(CORSConfig{AllowedOrigins: []string{invalid}}); err == nil {
			t.Fatalf("accepted invalid CORS origin %q", invalid)
		}
	}
}
