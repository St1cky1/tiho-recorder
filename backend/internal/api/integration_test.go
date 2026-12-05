// Интеграционные тесты сервиса api на настоящем Postgres (testcontainers-go, нужен Docker).
// Пропускаются с -short: make test-unit.
package api_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	httpadapter "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/http"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/domain"
	"github.com/St1cky1/tiho-recorder/backend/internal/api/usecase"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/migrate"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/postgres"
	"github.com/St1cky1/tiho-recorder/backend/migrations"
)

// Тот же образ, что в deploy/compose.yml.
const postgresImage = "postgres:18.7-alpine"

func startPostgres(t *testing.T) (*tcpostgres.PostgresContainer, string) {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	ctx := context.Background()
	ctr, err := tcpostgres.Run(ctx, postgresImage,
		tcpostgres.WithDatabase("tiho_test"),
		tcpostgres.WithUsername("tiho"),
		tcpostgres.WithPassword("tiho-test"),
		tcpostgres.BasicWaitStrategies(),
	)
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start postgres: %v", err)
	}
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("connection string: %v", err)
	}
	return ctr, dsn
}

func TestMigrationsUpDownUp(t *testing.T) {
	_, dsn := startPostgres(t)
	ctx := t.Context()

	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	m, err := migrate.New(pool, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()

	latest, err := m.Up(ctx)
	if err != nil {
		t.Fatalf("up: %v", err)
	}
	if latest < 1 {
		t.Fatalf("version after up = %d", latest)
	}
	var fn string
	if err := pool.QueryRow(ctx, `SELECT 'set_updated_at'::regproc::text`).Scan(&fn); err != nil {
		t.Fatalf("set_updated_at missing after up: %v", err)
	}

	// Каждая миграция обязана откатываться: прод откатывается на предыдущий тег.
	for v := latest; v > 0; {
		if v, err = m.Down(ctx); err != nil {
			t.Fatalf("down: %v", err)
		}
	}
	if v, err := m.Up(ctx); err != nil || v != latest {
		t.Fatalf("up again: version %d, err %v", v, err)
	}
	// Повторный up ничего не делает.
	if v, err := m.Up(ctx); err != nil || v != latest {
		t.Fatalf("idempotent up: version %d, err %v", v, err)
	}
}

func TestServerWithRealPostgres(t *testing.T) {
	ctr, dsn := startPostgres(t)
	ctx := t.Context()

	pool, err := postgres.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	system := usecase.NewSystem(pool, domain.RegistrationApproval, usecase.Limits{MaxUploadBytes: 1 << 20, MaxDurationSeconds: 60})
	srv := httptest.NewServer(httpadapter.NewRouter(httpadapter.Options{
		Log:            slog.New(slog.DiscardHandler),
		System:         system,
		AllowedHosts:   []string{"127.0.0.1"},
		RequestTimeout: 5 * time.Second,
		MaxBodyBytes:   1 << 10,
	}))
	defer srv.Close()

	get := func(path string) (int, map[string]any) {
		t.Helper()
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("GET %s: decode: %v", path, err)
		}
		return resp.StatusCode, body
	}

	if code, body := get("/api/v1/health"); code != http.StatusOK || body["registration_mode"] != "approval" {
		t.Fatalf("health: %d %v", code, body)
	}
	if code, body := get(httpadapter.ReadyPath); code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("ready: %d %v", code, body)
	}

	// База пропала: readiness честно говорит not_ready, а health (жив ли процесс) по-прежнему ok.
	stopCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := ctr.Stop(stopCtx, nil); err != nil {
		t.Fatalf("stop postgres: %v", err)
	}
	code, body := get(httpadapter.ReadyPath)
	if code != http.StatusServiceUnavailable {
		t.Fatalf("ready without db: %d %v", code, body)
	}
	if e, _ := body["error"].(map[string]any); e["code"] != "not_ready" || strings.Contains(e["message"].(string), "5432") {
		t.Fatalf("ready without db body: %v", body)
	}
	if code, _ := get("/api/v1/health"); code != http.StatusOK {
		t.Fatalf("health without db: %d", code)
	}
}
