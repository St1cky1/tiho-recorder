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
	"syscall"
	"time"
	_ "time/tzdata" // в distroless нет базы часовых поясов, а она нужна для проверки timezone пользователя

	httpadapter "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http"
	pgrepo "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/postgres"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/config"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/logger"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/migrate"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/postgres"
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

	system := usecase.NewSystem(pool, cfg.RegistrationMode, usecase.Limits{
		MaxUploadBytes:     cfg.MaxUploadBytes,
		MaxDurationSeconds: cfg.MaxDurationSeconds,
	})
	accounts, err := newAccounts(cfg, pgrepo.New(pool))
	if err != nil {
		return err
	}
	go cleanupLoop(ctx, log, accounts)

	srv := &http.Server{
		Addr: cfg.HTTPAddr,
		Handler: httpadapter.NewRouter(httpadapter.Options{
			Log:            log,
			System:         system,
			Accounts:       accounts,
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

// cleanupLoop раз в 10 минут удаляет устаревшие попытки входа, коды и сеансы.
// Несколько копий api могут делать это одновременно: удаление идемпотентно.
func cleanupLoop(ctx context.Context, log *slog.Logger, accounts *usecase.Accounts) {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		n, err := accounts.Cleanup(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Warn("auth cleanup failed", slog.String("error", err.Error()))
		case n > 0:
			log.Info("auth cleanup", slog.Int64("deleted", n))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
