// Команда pipeline — конвейер обработки записей «Тихо»: читает stt.requested из RabbitMQ, готовит аудио
// ffmpeg-ом, распознаёт речь через gRPC-сервис ml/stt; читает analysis.requested.<preset> и разбирает
// расшифровку своей языковой моделью (llama.cpp). Результаты кладёт в S3 и сообщает api событиями.
// Базы у pipeline нет. Здесь только связывание зависимостей и запуск.
//
//	pipeline [serve]       запустить обработчик
//	pipeline healthcheck   проверить готовность запущенного обработчика (для Docker HEALTHCHECK)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // в alpine нет базы часовых поясов, а сроки задач считаются по поясу пользователя

	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/consumer"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/ffmpeg"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/llm"
	s3store "github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/s3"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/adapter/stt"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/config"
	"github.com/St1cky1/tiho-recorder/backend/internal/pipeline/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/logger"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
)

// version задаётся при сборке: -ldflags "-X main.version=v1.2.3".
var version = "dev"

const usage = `usage: pipeline [serve | healthcheck]`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pipeline:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd = args[0]
	}
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	switch cmd {
	case "serve":
		return serve(ctx, cfg)
	case "healthcheck":
		return healthcheck(ctx, cfg)
	default:
		return errors.New(usage)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	log := logger.New(os.Stdout, "pipeline", cfg.LogLevel)
	if _, err := exec.LookPath(cfg.FFmpegPath); err != nil {
		return fmt.Errorf("ffmpeg not found (TIHO_FFMPEG_PATH): %w", err)
	}

	objects := s3store.New(cfg.S3)
	recognizer, err := stt.New(cfg.STTAddr, cfg.STTLanguage)
	if err != nil {
		return err
	}
	defer func() { _ = recognizer.Close() }()
	publisher := rabbitmq.NewPublisher(cfg.RabbitMQURL, "tiho-pipeline")
	defer func() { _ = publisher.Close() }()

	transcriber := usecase.NewTranscriber(objects, ffmpeg.FFmpeg{Bin: cfg.FFmpegPath}, recognizer, publisher, usecase.TranscriberConfig{
		MaxDurationSeconds: float64(cfg.MaxDurationSeconds),
		WorkDir:            cfg.WorkDir,
	}, log, nil)
	analyzer := usecase.NewAnalyzer(objects, llm.New(cfg.LLMAPIKey, cfg.LLMMaxTokens), publisher, usecase.AnalyzerConfig{
		Presets:       cfg.LLMPresets,
		MaxInputChars: cfg.LLMMaxInputChars,
		CallTimeout:   cfg.LLMTimeout,
	}, log, nil)

	// prefetch = числу обработчиков: каждый держит одну запись, остальные ждут в очереди и достанутся
	// свободной копии pipeline. Своя очередь у каждого пресета разбора: число её потребителей api показывает
	// как доступность модели.
	type worker struct {
		c *rabbitmq.Consumer
		h rabbitmq.Handler
	}
	workers := []worker{{rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{
		URL: cfg.RabbitMQURL, App: "tiho-pipeline", Queue: events.STTRequested,
		Prefetch: cfg.Concurrency, MaxAttempts: cfg.MaxAttempts, Log: log,
	}), consumer.STTRequested(transcriber)}}
	presets := make([]string, 0, len(cfg.LLMPresets))
	for p := range cfg.LLMPresets {
		presets = append(presets, p)
	}
	slices.Sort(presets)
	for _, p := range presets {
		workers = append(workers, worker{rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{
			URL: cfg.RabbitMQURL, App: "tiho-pipeline", Queue: events.AnalysisQueue(p),
			Prefetch: cfg.AnalysisConcurrency, MaxAttempts: cfg.MaxAttempts, Log: log,
		}), consumer.AnalysisRequested(analyzer)})
	}
	ready := func() bool {
		for _, w := range workers {
			if !w.c.Ready() {
				return false
			}
		}
		return true
	}

	health := &http.Server{
		Addr: cfg.HealthAddr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/readyz" {
				http.NotFound(w, r)
				return
			}
			if !ready() {
				http.Error(w, "not ready", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("ok"))
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := health.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("health server failed", slog.String("error", err.Error()))
		}
	}()

	log.Info("started", slog.String("version", version), slog.String("stt", cfg.STTAddr), slog.Int("concurrency", cfg.Concurrency),
		slog.Any("presets", presets))
	var wg sync.WaitGroup
	for _, w := range workers {
		wg.Go(func() { w.c.Run(ctx, w.h) })
	}
	<-ctx.Done()
	log.Info("shutting down")
	wg.Wait() // начатые записи возвращены в очередь
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = health.Shutdown(shutdownCtx)
	log.Info("stopped")
	return nil
}

// healthcheck обращается к /readyz своего же процесса (в образе нет curl).
func healthcheck(ctx context.Context, cfg config.Config) error {
	_, port, err := net.SplitHostPort(cfg.HealthAddr)
	if err != nil {
		return fmt.Errorf("TIHO_HEALTH_ADDR: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/readyz", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: HTTP %d", resp.StatusCode)
	}
	return nil
}
