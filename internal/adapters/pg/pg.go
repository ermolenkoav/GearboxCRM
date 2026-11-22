// Package pg implements app ports on PostgreSQL (pgx + sqlc). Repositories take the
// transaction from the context, so the same code runs inside and outside TxManager.Do.
package pg

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"gearboxcrm/internal/adapters/pg/db"
	"gearboxcrm/internal/domain"
)

//go:embed migrations/*.sql
var migrations embed.FS

type DB struct{ Pool *pgxpool.Pool }

func Open(ctx context.Context, url string, maxConns int32) (*DB, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("database url: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres (is `make db` running?): %w", err)
	}
	return &DB{Pool: pool}, nil
}

func (d *DB) Close() { d.Pool.Close() }

func (d *DB) Ping(ctx context.Context) error { return d.Pool.Ping(ctx) }

func (d *DB) provider() (*goose.Provider, *sql.DB, error) {
	sqlDB := stdlib.OpenDBFromPool(d.Pool)
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return nil, nil, err
	}
	locker, err := lock.NewPostgresSessionLocker() // advisory lock: one migrator at a time
	if err != nil {
		return nil, nil, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, sub, goose.WithSessionLocker(locker))
	return p, sqlDB, err
}

// Migrate applies pending migrations under a Postgres advisory lock.
func (d *DB) Migrate(ctx context.Context) error {
	p, sqlDB, err := d.provider()
	if err != nil {
		return err
	}
	defer func() { _ = sqlDB.Close() }()
	_, err = p.Up(ctx)
	return err
}

// MigrationStatus lists migrations with applied flags.
func (d *DB) MigrationStatus(ctx context.Context) ([]string, error) {
	p, sqlDB, err := d.provider()
	if err != nil {
		return nil, err
	}
	defer func() { _ = sqlDB.Close() }()
	st, err := p.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(st))
	for _, s := range st {
		out = append(out, fmt.Sprintf("%-8s %s", s.State, s.Source.Path))
	}
	return out, nil
}

type txKey struct{}

// Do runs fn in a transaction (nested calls reuse the outer one).
func (d *DB) Do(ctx context.Context, fn func(ctx context.Context) error) error {
	if _, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return fn(ctx)
	}
	return pgx.BeginFunc(ctx, d.Pool, func(tx pgx.Tx) error {
		return fn(context.WithValue(ctx, txKey{}, tx))
	})
}

// q returns queries bound to the context's transaction or the pool.
func (d *DB) q(ctx context.Context) *db.Queries {
	if tx, ok := ctx.Value(txKey{}).(pgx.Tx); ok {
		return db.New(tx)
	}
	return db.New(d.Pool)
}

// mapErr converts driver errors to domain errors.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrNotFound
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		switch pe.Code {
		case "23505", "23503": // unique / foreign key (in use or cross-master reference)
			return fmt.Errorf("%w: %s", domain.ErrConflict, pe.ConstraintName)
		}
	}
	return err
}

// rows maps an :execrows result: zero rows → ErrNotFound.
func rows(n int64, err error) error {
	if err != nil {
		return mapErr(err)
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func speedPtr(f *float64) *domain.Speed {
	if f == nil {
		return nil
	}
	s := domain.Speed(*f)
	return &s
}

func floatPtr(s *domain.Speed) *float64 {
	if s == nil {
		return nil
	}
	f := float64(*s)
	return &f
}

func strPtr(s *string) *string { return s }

func part(id int64, mID *int64, mName, name, kind string, cat *string, unit, comment string) domain.Part {
	return domain.Part{ID: id, ManufacturerID: mID, ManufacturerName: mName, Name: name, Kind: domain.PartKind(kind),
		CategoryCode: strPtr(cat), Unit: domain.Unit(unit), Comment: comment}
}
