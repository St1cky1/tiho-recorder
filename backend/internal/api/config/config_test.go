package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
)

const pepper = "test-pepper-0123456789abcdef0123456789"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"TIHO_DATABASE_URL": "postgres://example", "TIHO_AUTH_PEPPER": pepper,
		"TIHO_S3_ACCESS_KEY": "ak", "TIHO_S3_SECRET_KEY": "sk", "TIHO_RABBITMQ_URL": "amqp://example"}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if got := strings.Join(cfg.AllowedHosts, ","); got != "localhost,127.0.0.1" {
		t.Errorf("AllowedHosts = %q", got)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("LogLevel = %v", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 15*time.Second || cfg.RequestTimeout != 30*time.Second {
		t.Errorf("timeouts = %v, %v", cfg.ShutdownTimeout, cfg.RequestTimeout)
	}
	if cfg.RegistrationMode != domain.RegistrationClosed {
		t.Errorf("RegistrationMode = %q", cfg.RegistrationMode)
	}
	if cfg.MaxUploadBytes != 104857600 || cfg.MaxDurationSeconds != 2700 || cfg.MaxBodyBytes != 1<<20 {
		t.Errorf("limits = %d, %d, %d", cfg.MaxUploadBytes, cfg.MaxDurationSeconds, cfg.MaxBodyBytes)
	}
	if !cfg.CookieSecure || cfg.SessionTTL != 30*24*time.Hour || cfg.DefaultTimezone != "Europe/Berlin" ||
		cfg.DefaultLocale != "ru" || strings.Join(cfg.ModelPresets, ",") != "fast,smart" {
		t.Errorf("auth defaults = %+v", cfg)
	}
	if cfg.S3Endpoint != "http://localhost:8333" || cfg.S3PublicEndpoint != cfg.S3Endpoint ||
		cfg.S3Bucket != "tiho-recordings" || cfg.UploadTTL != 24*time.Hour {
		t.Errorf("storage defaults = %q, %q, %q, %v", cfg.S3Endpoint, cfg.S3PublicEndpoint, cfg.S3Bucket, cfg.UploadTTL)
	}
}

func TestLoadOverrides(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"TIHO_DATABASE_URL":         "postgres://example",
		"TIHO_AUTH_PEPPER":          pepper,
		"TIHO_S3_ACCESS_KEY":        "ak",
		"TIHO_S3_SECRET_KEY":        "sk",
		"TIHO_RABBITMQ_URL":         "amqp://example",
		"TIHO_S3_PUBLIC_ENDPOINT":   "http://192.168.1.20:8333",
		"TIHO_HTTP_ADDR":            "127.0.0.1:9000",
		"TIHO_ALLOWED_HOSTS":        " Tiho.Example.com , 192.168.1.20,::1",
		"TIHO_LOG_LEVEL":            "debug",
		"TIHO_SHUTDOWN_TIMEOUT":     "3s",
		"TIHO_REGISTRATION_MODE":    "approval",
		"TIHO_MAX_DURATION_SECONDS": "600",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := strings.Join(cfg.AllowedHosts, ","); got != "tiho.example.com,192.168.1.20,::1" {
		t.Errorf("AllowedHosts = %q", got)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.LogLevel != slog.LevelDebug || cfg.ShutdownTimeout != 3*time.Second {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.RegistrationMode != domain.RegistrationApproval || cfg.MaxDurationSeconds != 600 {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.S3PublicEndpoint != "http://192.168.1.20:8333" {
		t.Errorf("S3PublicEndpoint = %q", cfg.S3PublicEndpoint)
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	_, err := Load(env(map[string]string{
		"TIHO_ALLOWED_HOSTS":     "https://tiho.example.com",
		"TIHO_LOG_LEVEL":         "loud",
		"TIHO_SHUTDOWN_TIMEOUT":  "soon",
		"TIHO_MAX_UPLOAD_BYTES":  "-1",
		"TIHO_REGISTRATION_MODE": "open",
		"TIHO_AUTH_PEPPER":       "short",
		"TIHO_COOKIE_SECURE":     "maybe",
		"TIHO_DEFAULT_TIMEZONE":  "Mars/Olympus",
	}))
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{
		"TIHO_DATABASE_URL", "TIHO_ALLOWED_HOSTS", "TIHO_LOG_LEVEL",
		"TIHO_SHUTDOWN_TIMEOUT", "TIHO_MAX_UPLOAD_BYTES", "TIHO_REGISTRATION_MODE",
		"TIHO_AUTH_PEPPER", "TIHO_COOKIE_SECURE", "TIHO_DEFAULT_TIMEZONE",
		"TIHO_S3_ACCESS_KEY", "TIHO_S3_SECRET_KEY", "TIHO_RABBITMQ_URL",
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %s: %v", want, err)
		}
	}
}

func TestLoadErrorDoesNotLeakDatabaseURL(t *testing.T) {
	_, err := Load(env(map[string]string{
		"TIHO_DATABASE_URL": "postgres://user:secret-password@db/tiho",
		"TIHO_AUTH_PEPPER":  "secret-pepper",
		"TIHO_LOG_LEVEL":    "loud",
	}))
	if err == nil || strings.Contains(err.Error(), "secret-password") || strings.Contains(err.Error(), "secret-pepper") {
		t.Fatalf("err = %v", err)
	}
}
