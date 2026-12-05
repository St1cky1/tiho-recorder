// Package testenv — настоящий Postgres для тестов (testcontainers-go, нужен Docker).
//
// Один контейнер на тестовый бинарник; каждый тест получает свою пустую базу, склонированную
// из шаблона с применёнными миграциями (CREATE DATABASE ... TEMPLATE — десятки миллисекунд).
// Тесты с -short пропускаются. Используется только из *_test.go.
package testenv

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/St1cky1/tiho-recorder/backend/internal/platform/migrate"
	"github.com/St1cky1/tiho-recorder/backend/internal/platform/postgres"
	"github.com/St1cky1/tiho-recorder/backend/migrations"
)

// Image — тот же образ, что в deploy/compose.yml.
const Image = "postgres:18.7-alpine"

const templateDB = "tiho_template"

var (
	once    sync.Once
	initErr error
	ctr     *tcpostgres.PostgresContainer
	admin   *pgxpool.Pool
	counter atomic.Int64
)

func setup() error {
	ctx := context.Background()
	var err error
	// Контейнер живёт до конца процесса; его удалит Ryuk (сборщик testcontainers).
	ctr, err = tcpostgres.Run(ctx, Image,
		tcpostgres.WithDatabase("postgres"),
		tcpostgres.WithUsername("tiho"),
		tcpostgres.WithPassword("tiho-test"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		return fmt.Errorf("start postgres: %w", err)
	}
	if admin, err = connect(ctx, "postgres"); err != nil {
		return err
	}
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+templateDB); err != nil {
		return fmt.Errorf("create template: %w", err)
	}
	tpl, err := connect(ctx, templateDB)
	if err != nil {
		return err
	}
	defer tpl.Close()
	m, err := migrate.New(tpl, migrations.FS)
	if err != nil {
		return err
	}
	defer func() { _ = m.Close() }()
	_, err = m.Up(ctx)
	return err
}

func connect(ctx context.Context, db string) (*pgxpool.Pool, error) {
	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	u.Path = "/" + db
	return postgres.Connect(ctx, u.String())
}

// Postgres возвращает пул к новой базе с актуальной схемой. Пул закрывается в t.Cleanup.
func Postgres(t testing.TB) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	once.Do(func() { initErr = setup() })
	if initErr != nil {
		t.Fatalf("testenv: %v", initErr)
	}
	ctx := context.Background()
	name := fmt.Sprintf("tiho_test_%d", counter.Add(1))
	if _, err := admin.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, templateDB)); err != nil {
		t.Fatalf("testenv: create database: %v", err)
	}
	pool, err := connect(ctx, name)
	if err != nil {
		t.Fatalf("testenv: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}
