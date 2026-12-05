// Package migrate применяет SQL-миграции goose, встроенные в бинарник.
package migrate

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Migrator управляет схемой одной базы.
type Migrator struct {
	db       *sql.DB
	provider *goose.Provider
}

// New оборачивает пул pgx в database/sql (goose работает через него).
// Close у Migrator закрывает только обёртку, сам пул остаётся у вызывающего.
func New(pool *pgxpool.Pool, migrations fs.FS) (*Migrator, error) {
	db := stdlib.OpenDBFromPool(pool)
	p, err := goose.NewProvider(goose.DialectPostgres, db, migrations)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return &Migrator{db: db, provider: p}, nil
}

// Close освобождает обёртку database/sql.
func (m *Migrator) Close() error { return m.db.Close() }

// Up применяет все новые миграции и возвращает итоговую версию схемы.
func (m *Migrator) Up(ctx context.Context) (int64, error) {
	if _, err := m.provider.Up(ctx); err != nil {
		return 0, fmt.Errorf("migrate up: %w", err)
	}
	return m.provider.GetDBVersion(ctx)
}

// Down откатывает одну последнюю миграцию.
func (m *Migrator) Down(ctx context.Context) (int64, error) {
	if _, err := m.provider.Down(ctx); err != nil {
		return 0, fmt.Errorf("migrate down: %w", err)
	}
	return m.provider.GetDBVersion(ctx)
}

// Version возвращает текущую версию схемы.
func (m *Migrator) Version(ctx context.Context) (int64, error) {
	return m.provider.GetDBVersion(ctx)
}

// Status печатает состояние каждой миграции.
func (m *Migrator) Status(ctx context.Context, w io.Writer) error {
	statuses, err := m.provider.Status(ctx)
	if err != nil {
		return fmt.Errorf("migrate status: %w", err)
	}
	for _, s := range statuses {
		applied := "pending"
		if s.State == goose.StateApplied {
			applied = "applied " + s.AppliedAt.Format("2006-01-02 15:04:05")
		}
		if _, err := fmt.Fprintf(w, "%5d  %-40s %s\n", s.Source.Version, s.Source.Path, applied); err != nil {
			return err
		}
	}
	return nil
}
