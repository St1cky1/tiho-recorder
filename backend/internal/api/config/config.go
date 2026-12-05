// Package config собирает настройки сервиса api из переменных окружения.
package config

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/config"
)

// Config — настройки сервиса api. Полный список переменных — в deploy/.env.example.
type Config struct {
	HTTPAddr        string        // TIHO_HTTP_ADDR, адрес прослушивания
	DatabaseURL     string        // TIHO_DATABASE_URL, обязательна; содержит пароль, не логируется
	AllowedHosts    []string      // TIHO_ALLOWED_HOSTS, допустимые Host и Origin (имена без порта)
	LogLevel        slog.Level    // TIHO_LOG_LEVEL: debug, info, warn, error
	ShutdownTimeout time.Duration // TIHO_SHUTDOWN_TIMEOUT, сколько ждать незавершённые запросы при остановке
	RequestTimeout  time.Duration // TIHO_REQUEST_TIMEOUT, срок обработки одного запроса
	MaxBodyBytes    int64         // TIHO_MAX_BODY_BYTES, лимит тела запроса (аудио идёт мимо api, прямо в S3)

	RegistrationMode   domain.RegistrationMode // TIHO_REGISTRATION_MODE: closed, approval
	MaxUploadBytes     int64                   // TIHO_MAX_UPLOAD_BYTES, лимит размера записи
	MaxDurationSeconds int64                   // TIHO_MAX_DURATION_SECONDS, лимит длительности записи

	AuthPepper      []byte        // TIHO_AUTH_PEPPER, обязателен, ≥32 байт: HMAC кодов входа и IP. Смена гасит выданные коды
	SessionTTL      time.Duration // TIHO_SESSION_TTL, скользящий срок сеанса
	CookieSecure    bool          // TIHO_COOKIE_SECURE, Secure у cookie админки; false только для локального HTTP
	DefaultTimezone string        // TIHO_DEFAULT_TIMEZONE, часовой пояс новых пользователей (IANA)
	DefaultLocale   string        // TIHO_DEFAULT_LOCALE
	ModelPresets    []string      // TIHO_MODEL_PRESETS, пресеты моделей; первый — по умолчанию

	S3Endpoint       string        // TIHO_S3_ENDPOINT, адрес S3 для сервера
	S3PublicEndpoint string        // TIHO_S3_PUBLIC_ENDPOINT, адрес S3 в подписанных URL (его видит телефон); по умолчанию TIHO_S3_ENDPOINT
	S3Region         string        // TIHO_S3_REGION
	S3Bucket         string        // TIHO_S3_BUCKET
	S3AccessKey      string        // TIHO_S3_ACCESS_KEY, обязателен
	S3SecretKey      string        // TIHO_S3_SECRET_KEY, обязателен; не логируется
	UploadTTL        time.Duration // TIHO_UPLOAD_TTL, сколько живёт незавершённая загрузка

	RabbitMQURL string // TIHO_RABBITMQ_URL, обязателен; содержит пароль, не логируется

	STTStallTimeout      time.Duration // TIHO_STT_STALL_TIMEOUT, через сколько без прогресса распознавание считается зависшим
	AnalysisStallTimeout time.Duration // TIHO_ANALYSIS_STALL_TIMEOUT, то же для разбора (с запасными моделями и повторами)
	EventAttempts        int           // TIHO_EVENT_ATTEMPTS, попыток обработать событие конвейера до DLQ
}

// Load читает настройки через getenv и возвращает все ошибки сразу.
func Load(getenv func(string) string) (Config, error) {
	env := config.NewEnv(getenv)
	cfg := Config{
		HTTPAddr:             env.String("TIHO_HTTP_ADDR", ":8080"),
		DatabaseURL:          env.Required("TIHO_DATABASE_URL"),
		AllowedHosts:         env.Hosts("TIHO_ALLOWED_HOSTS", "localhost,127.0.0.1"),
		LogLevel:             env.LogLevel("TIHO_LOG_LEVEL", slog.LevelInfo),
		ShutdownTimeout:      env.Duration("TIHO_SHUTDOWN_TIMEOUT", 15*time.Second),
		RequestTimeout:       env.Duration("TIHO_REQUEST_TIMEOUT", 30*time.Second),
		MaxBodyBytes:         env.PositiveInt("TIHO_MAX_BODY_BYTES", 1<<20),
		RegistrationMode:     domain.RegistrationClosed,
		MaxUploadBytes:       env.PositiveInt("TIHO_MAX_UPLOAD_BYTES", 100<<20),
		MaxDurationSeconds:   env.PositiveInt("TIHO_MAX_DURATION_SECONDS", 45*60),
		AuthPepper:           env.Secret("TIHO_AUTH_PEPPER", 32),
		SessionTTL:           env.Duration("TIHO_SESSION_TTL", 30*24*time.Hour),
		CookieSecure:         env.Bool("TIHO_COOKIE_SECURE", true),
		DefaultTimezone:      env.String("TIHO_DEFAULT_TIMEZONE", "Europe/Berlin"),
		DefaultLocale:        env.String("TIHO_DEFAULT_LOCALE", "ru"),
		ModelPresets:         env.List("TIHO_MODEL_PRESETS", "fast,smart"),
		S3Endpoint:           env.String("TIHO_S3_ENDPOINT", "http://localhost:8333"),
		S3Region:             env.String("TIHO_S3_REGION", "us-east-1"),
		S3Bucket:             env.String("TIHO_S3_BUCKET", "tiho-recordings"),
		S3AccessKey:          env.Required("TIHO_S3_ACCESS_KEY"),
		S3SecretKey:          env.Required("TIHO_S3_SECRET_KEY"),
		UploadTTL:            env.Duration("TIHO_UPLOAD_TTL", 24*time.Hour),
		RabbitMQURL:          env.Required("TIHO_RABBITMQ_URL"),
		STTStallTimeout:      env.Duration("TIHO_STT_STALL_TIMEOUT", 30*time.Minute),
		AnalysisStallTimeout: env.Duration("TIHO_ANALYSIS_STALL_TIMEOUT", time.Hour),
		EventAttempts:        int(min(env.PositiveInt("TIHO_EVENT_ATTEMPTS", 10), 100)),
	}
	cfg.S3PublicEndpoint = env.String("TIHO_S3_PUBLIC_ENDPOINT", cfg.S3Endpoint)
	if err := domain.ValidateTimezone(cfg.DefaultTimezone); err != nil {
		env.Fail("TIHO_DEFAULT_TIMEZONE", err)
	}
	if err := domain.ValidateLocale(cfg.DefaultLocale); err != nil {
		env.Fail("TIHO_DEFAULT_LOCALE", err)
	}
	if s := env.String("TIHO_REGISTRATION_MODE", ""); s != "" {
		m, err := domain.ParseRegistrationMode(s)
		if err != nil {
			env.Fail("TIHO_REGISTRATION_MODE", err)
		}
		cfg.RegistrationMode = m
	}
	if err := env.Err(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// FromEnv — Load для окружения процесса.
func FromEnv() (Config, error) { return Load(os.Getenv) }
