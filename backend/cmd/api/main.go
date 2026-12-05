// Команда api — публичный REST-сервис «Тихо». Здесь только связывание зависимостей и запуск.
//
//	api [serve]                    запустить HTTP-сервер
//	api migrate up|down|status     управлять схемой базы
//	api healthcheck                проверить готовность запущенного сервера (для Docker HEALTHCHECK)
//	api admin ...                  управлять пользователями с сервера (api admin help)
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
	_ "time/tzdata" // в distroless нет базы часовых поясов, а она нужна для проверки timezone пользователя

	"github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/consumer"
	httpadapter "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http"
	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	s3store "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/s3"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/config"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/events"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/logger"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/migrate"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/rabbitmq"
	"github.com/St1cky1/tiho-recorder/backend/migrations"
)

// version задаётся при сборке: -ldflags "-X main.version=v1.2.3".
var version = "dev"

const usage = `usage: api [serve | migrate up|down|status | healthcheck | admin ...]`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "api:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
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
	case "migrate":
		return runMigrate(ctx, cfg, args)
	case "healthcheck":
		return healthcheck(ctx, cfg)
	case "admin":
		return runAdmin(ctx, cfg, args, os.Stdout)
	default:
		return errors.New(usage)
	}
}

func serve(ctx context.Context, cfg config.Config) error {
	log := logger.New(os.Stdout, "api", cfg.LogLevel)

	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	objects := s3store.New(s3store.Config{
		Endpoint:       cfg.S3Endpoint,
		PublicEndpoint: cfg.S3PublicEndpoint,
		Region:         cfg.S3Region,
		Bucket:         cfg.S3Bucket,
		AccessKey:      cfg.S3AccessKey,
		SecretKey:      cfg.S3SecretKey,
	})
	// Очереди разбора по пресетам объявляются заранее: запрос, опубликованный до запуска pipeline, не пропадёт.
	presetQueues := make([]string, len(cfg.ModelPresets))
	for i, p := range cfg.ModelPresets {
		presetQueues[i] = events.AnalysisQueue(p)
	}
	publisher := rabbitmq.NewPublisher(cfg.RabbitMQURL, "tiho-api", presetQueues...)
	defer func() { _ = publisher.Close() }()

	system := usecase.NewSystem(pool, cfg.RegistrationMode, usecase.Limits{
		MaxUploadBytes:     cfg.MaxUploadBytes,
		MaxDurationSeconds: cfg.MaxDurationSeconds,
	}, objects)
	accounts, err := newAccounts(cfg, pgrepo.New(pool))
	if err != nil {
		return err
	}
	store := pgrepo.NewRecordings(pool)
	recordings := usecase.NewRecordings(store, objects, usecase.RecordingsConfig{
		Limits:       domain.UploadLimits{MaxBytes: cfg.MaxUploadBytes, MaxDurationSeconds: cfg.MaxDurationSeconds},
		ModelPresets: cfg.ModelPresets,
		UploadTTL:    cfg.UploadTTL,
		PartURLTTL:   time.Hour,
		GetURLTTL:    5 * time.Minute,
	}, nil)
	relay := usecase.NewOutboxRelay(store.Outbox(), publisher, nil)
	processing := usecase.NewProcessing(store, objects, nil)
	analyses := usecase.NewAnalyses(store, publisher, cfg.ModelPresets, nil)
	var workers sync.WaitGroup
	workers.Go(func() { cleanupLoop(ctx, log, cfg, accounts, recordings, relay, processing) })
	workers.Go(func() { relayLoop(ctx, log, relay) })
	for queue, handler := range consumer.Handlers(processing) {
		c := rabbitmq.NewConsumer(rabbitmq.ConsumerConfig{
			URL: cfg.RabbitMQURL, App: "tiho-api", Queue: queue, Prefetch: 4, MaxAttempts: cfg.EventAttempts, Log: log,
		})
		workers.Go(func() { c.Run(ctx, handler) })
	}

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpadapter.NewRouter(httpadapter.Options{
			Log:            log,
			System:         system,
			Accounts:       accounts,
			Recordings:     recordings,
			Analyses:       analyses,
			AllowedHosts:   cfg.AllowedHosts,
			RequestTimeout: cfg.RequestTimeout,
			MaxBodyBytes:   cfg.MaxBodyBytes,
			CookieSecure:   cfg.CookieSecure,
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       cfg.RequestTimeout,
		WriteTimeout:      cfg.RequestTimeout + 5*time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", slog.String("addr", cfg.HTTPAddr), slog.String("version", version))
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	// SIGTERM: перестаём принимать новые соединения и ждём текущие запросы.
	log.Info("shutting down", slog.String("timeout", cfg.ShutdownTimeout.String()))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("http shutdown: %w", err)
	}
	workers.Wait() // начатые события дообработаны или возвращены в очередь
	log.Info("stopped")
	return nil
}

func runMigrate(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	pool, err := postgres.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := migrate.New(pool, migrations.FS)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()

	var v int64
	switch args[0] {
	case "up":
		v, err = m.Up(ctx)
	case "down":
		v, err = m.Down(ctx)
	case "status":
		return m.Status(ctx, os.Stdout)
	default:
		return errors.New(usage)
	}
	if err != nil {
		return err
	}
	fmt.Printf("schema version %d\n", v)
	return nil
}

// healthcheck обращается к readiness своего же сервера. В distroless-образе нет curl,
// поэтому проверку для Docker делает сам бинарник.
func healthcheck(ctx context.Context, cfg config.Config) error {
	_, port, err := net.SplitHostPort(cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("TIHO_HTTP_ADDR: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+httpadapter.ReadyPath, nil)
	if err != nil {
		return err
	}
	// Сервер принимает только Host из списка, поэтому представляемся первым разрешённым именем.
	req.Host = cfg.AllowedHosts[0]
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

func newAccounts(cfg config.Config, repo usecase.Repo) (*usecase.Accounts, error) {
	return usecase.NewAccounts(repo, usecase.AccountsConfig{
		RegistrationMode: cfg.RegistrationMode,
		SessionTTL:       cfg.SessionTTL,
		DefaultTimezone:  cfg.DefaultTimezone,
		DefaultLocale:    cfg.DefaultLocale,
		ModelPresets:     cfg.ModelPresets,
		Pepper:           cfg.AuthPepper,
	}, nil)
}

// cleanupLoop раз в 5 минут удаляет устаревшие попытки входа, коды и сеансы, отменяет просроченные
// загрузки, чистит outbox и inbox и переводит в ошибку зависшие распознавания и разборы.
// Копии api могут делать это одновременно: всё идемпотентно.
func cleanupLoop(ctx context.Context, log *slog.Logger, cfg config.Config, accounts *usecase.Accounts, recordings *usecase.Recordings,
	relay *usecase.OutboxRelay, processing *usecase.Processing) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		n, err := accounts.Cleanup(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("auth cleanup failed", slog.String("error", err.Error()))
		case n > 0:
			log.Info("auth cleanup", slog.Int64("deleted", n))
		}
		aborted, err := recordings.CleanupUploads(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("upload cleanup failed", slog.String("error", err.Error()))
		case aborted > 0:
			log.Info("upload cleanup", slog.Int("aborted", aborted))
		}
		if _, err := relay.Cleanup(ctx); err != nil && ctx.Err() == nil {
			log.Warn("outbox cleanup failed", slog.String("error", err.Error()))
		}
		if _, err := processing.Cleanup(ctx); err != nil && ctx.Err() == nil {
			log.Warn("inbox cleanup failed", slog.String("error", err.Error()))
		}
		stalled, err := processing.FailStalled(ctx, cfg.STTStallTimeout, cfg.AnalysisStallTimeout)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("stalled processing check failed", slog.String("error", err.Error()))
		case stalled > 0:
			log.Warn("stalled processing failed", slog.Int("recordings", stalled))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// relayLoop публикует события outbox в RabbitMQ. Пока брокер недоступен, события копятся в базе,
// а попытки идут всё реже (до 30 с); после восстановления очередь разбирается целиком.
func relayLoop(ctx context.Context, log *slog.Logger, relay *usecase.OutboxRelay) {
	const batch = 100
	wait, failing := time.Second, false
	for {
		n, err := relay.PublishBatch(ctx, batch)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			if !failing {
				log.Warn("outbox publish failing", slog.String("error", err.Error()))
			}
			failing, wait = true, min(wait*2, 30*time.Second)
		default:
			if failing {
				log.Info("outbox publish recovered")
			}
			failing, wait = false, time.Second
			if n == batch {
				continue // есть ещё: не ждём
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
