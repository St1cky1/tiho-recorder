// Package config собирает настройки сервиса pipeline из переменных окружения.
package config

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/St1cky1/tiho-recorder/backend/internal/platform/config"
	s3client "github.com/St1cky1/tiho-recorder/backend/internal/platform/s3"
)

// Config — настройки pipeline. Имена переменных S3, RabbitMQ и лимитов те же, что у api.
type Config struct {
	LogLevel    slog.Level // TIHO_LOG_LEVEL
	HealthAddr  string     // TIHO_HEALTH_ADDR, адрес /readyz (для healthcheck контейнера)
	RabbitMQURL string     // TIHO_RABBITMQ_URL, обязателен; содержит пароль, не логируется

	S3 s3client.Config // TIHO_S3_ENDPOINT, TIHO_S3_REGION, TIHO_S3_BUCKET, TIHO_S3_ACCESS_KEY, TIHO_S3_SECRET_KEY

	STTAddr     string // TIHO_STT_ADDR, адрес gRPC-сервиса распознавания (host:port)
	STTLanguage string // TIHO_STT_LANGUAGE, язык речи; пусто — определять автоматически

	MaxDurationSeconds int64  // TIHO_MAX_DURATION_SECONDS, лимит длительности записи (как у api)
	MaxAttempts        int    // TIHO_MAX_ATTEMPTS, попыток на запись до окончательной ошибки
	Concurrency        int    // TIHO_CONCURRENCY, записей в работе одновременно
	FFmpegPath         string // TIHO_FFMPEG_PATH
	WorkDir            string // TIHO_WORK_DIR, временные файлы задач; по умолчанию системная временная папка
}

// Load читает настройки через getenv и возвращает все ошибки сразу.
func Load(getenv func(string) string) (Config, error) {
	env := config.NewEnv(getenv)
	cfg := Config{
		LogLevel:    env.LogLevel("TIHO_LOG_LEVEL", slog.LevelInfo),
		HealthAddr:  env.String("TIHO_HEALTH_ADDR", ":8081"),
		RabbitMQURL: env.Required("TIHO_RABBITMQ_URL"),
		S3: s3client.Config{
			Endpoint:  env.String("TIHO_S3_ENDPOINT", "http://localhost:8333"),
			Region:    env.String("TIHO_S3_REGION", "us-east-1"),
			Bucket:    env.String("TIHO_S3_BUCKET", "tiho-recordings"),
			AccessKey: env.Required("TIHO_S3_ACCESS_KEY"),
			SecretKey: env.Required("TIHO_S3_SECRET_KEY"),
		},
		STTAddr:            env.String("TIHO_STT_ADDR", "localhost:50051"),
		STTLanguage:        env.String("TIHO_STT_LANGUAGE", "ru"),
		MaxDurationSeconds: env.PositiveInt("TIHO_MAX_DURATION_SECONDS", 45*60),
		MaxAttempts:        int(min(env.PositiveInt("TIHO_MAX_ATTEMPTS", 5), 100)),
		Concurrency:        int(min(env.PositiveInt("TIHO_CONCURRENCY", 1), 64)),
		FFmpegPath:         env.String("TIHO_FFMPEG_PATH", "ffmpeg"),
		WorkDir:            env.String("TIHO_WORK_DIR", os.TempDir()),
	}
	if err := env.Err(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// FromEnv — Load для окружения процесса.
func FromEnv() (Config, error) { return Load(os.Getenv) }
