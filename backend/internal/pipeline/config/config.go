// Package config собирает настройки сервиса pipeline из переменных окружения.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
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

	// LLMPresets — TIHO_LLM_PRESETS, JSON: пресет → модели по порядку (следующая — запасная), например
	// {"fast":[{"url":"http://localhost:8090/v1","model":"qwen3-4b"}]}. Пресеты должны совпадать с
	// TIHO_MODEL_PRESETS у api: pipeline читает очередь только своих пресетов.
	LLMPresets          map[string][]usecase.Model
	LLMAPIKey           string        // TIHO_LLM_API_KEY, необязательный Bearer для сервера моделей; не логируется
	LLMTimeout          time.Duration // TIHO_LLM_TIMEOUT, предел одного ответа модели
	LLMMaxInputChars    int           // TIHO_LLM_MAX_INPUT_CHARS, сколько символов расшифровки уходит в промпт
	LLMMaxTokens        int           // TIHO_LLM_MAX_TOKENS, предел длины ответа модели
	AnalysisConcurrency int           // TIHO_ANALYSIS_CONCURRENCY, разборов одновременно на пресет
}

// defaultLLMPresets — оба пресета на одном локальном llama-server (make llm-run).
const defaultLLMPresets = `{"fast":[{"url":"http://localhost:8090/v1","model":"local"}],"smart":[{"url":"http://localhost:8090/v1","model":"local"}]}`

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
		STTAddr:             env.String("TIHO_STT_ADDR", "localhost:50051"),
		STTLanguage:         env.String("TIHO_STT_LANGUAGE", "ru"),
		MaxDurationSeconds:  env.PositiveInt("TIHO_MAX_DURATION_SECONDS", 45*60),
		MaxAttempts:         int(min(env.PositiveInt("TIHO_MAX_ATTEMPTS", 5), 100)),
		Concurrency:         int(min(env.PositiveInt("TIHO_CONCURRENCY", 1), 64)),
		FFmpegPath:          env.String("TIHO_FFMPEG_PATH", "ffmpeg"),
		WorkDir:             env.String("TIHO_WORK_DIR", os.TempDir()),
		LLMAPIKey:           env.String("TIHO_LLM_API_KEY", ""),
		LLMTimeout:          env.Duration("TIHO_LLM_TIMEOUT", 15*time.Minute),
		LLMMaxInputChars:    int(min(env.PositiveInt("TIHO_LLM_MAX_INPUT_CHARS", 48000), 1_000_000)),
		LLMMaxTokens:        int(min(env.PositiveInt("TIHO_LLM_MAX_TOKENS", 4096), 65536)),
		AnalysisConcurrency: int(min(env.PositiveInt("TIHO_ANALYSIS_CONCURRENCY", 1), 64)),
	}
	presets, err := parsePresets(env.String("TIHO_LLM_PRESETS", defaultLLMPresets))
	if err != nil {
		return Config{}, fmt.Errorf("config: TIHO_LLM_PRESETS: %w", err)
	}
	cfg.LLMPresets = presets
	if err := env.Err(); err != nil {
		return Config{}, fmt.Errorf("config: %w", err)
	}
	return cfg, nil
}

// FromEnv — Load для окружения процесса.
func FromEnv() (Config, error) { return Load(os.Getenv) }

var presetName = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// parsePresets проверяет пресеты: имена годятся для имени очереди, у каждого есть модели с http(s)-адресом.
func parsePresets(raw string) (map[string][]usecase.Model, error) {
	var presets map[string][]usecase.Model
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields() // опечатка в поле не должна молча давать пустую модель
	if err := dec.Decode(&presets); err != nil {
		return nil, errors.New("not a JSON object of preset → [{url, model}]")
	}
	if len(presets) == 0 {
		return nil, errors.New("at least one preset is required")
	}
	for name, models := range presets {
		if !presetName.MatchString(name) {
			return nil, fmt.Errorf("preset name %q: use a-z, 0-9, _ and -", name)
		}
		if len(models) == 0 {
			return nil, fmt.Errorf("preset %q has no models", name)
		}
		for _, m := range models {
			u, err := url.Parse(m.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return nil, fmt.Errorf("preset %q: model url must be an http(s) URL with a host", name)
			}
			if strings.TrimSpace(m.Name) == "" {
				return nil, fmt.Errorf("preset %q: model name is required", name)
			}
		}
	}
	return presets, nil
}
