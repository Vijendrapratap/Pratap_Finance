package db

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var istLoc = mustLoadIST()

func mustLoadIST() *time.Location {
	loc, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 5*3600+30*60)
	}
	return loc
}

// NewPool creates a configured pgxpool.Pool for database operations.
func NewPool(ctx context.Context, databaseURL string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse db url: %w", err)
	}
	cfg.MaxConns = 25
	cfg.MinConns = 2
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect db pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return pool, nil
}

// WithTenantTx runs fn inside a PostgreSQL transaction with RLS tenant and actor context set locally.
func WithTenantTx(
	ctx context.Context,
	pool *pgxpool.Pool,
	tenantID uuid.UUID,
	actorID uuid.UUID,
	actorRole string,
	fn func(tx pgx.Tx) error,
) error {
	if tenantID == uuid.Nil {
		return fmt.Errorf("tenantID is required for tenant-scoped transaction")
	}
	if actorRole == "" {
		actorRole = "SYSTEM"
	}

	tx, err := pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var actorStr string
	if actorID != uuid.Nil {
		actorStr = actorID.String()
	}

	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.current_tenant_id', $1, true),
		        set_config('app.current_actor_id', $2, true),
		        set_config('app.current_actor_role', $3, true)`,
		tenantID.String(), actorStr, actorRole,
	); err != nil {
		return fmt.Errorf("set tenant RLS context: %w", err)
	}

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

// IndianFY returns the Indian Financial Year (April 1 - March 31) in Asia/Kolkata, e.g. "2026-27".
func IndianFY(t time.Time) string {
	ist := t.In(istLoc)
	startYear := ist.Year()
	if ist.Month() < time.April {
		startYear--
	}
	endShort := (startYear + 1) % 100
	return fmt.Sprintf("%04d-%02d", startYear, endShort)
}

// IndianFYBounds returns the inclusive April 1 and March 31 dates (in Asia/Kolkata) for a "YYYY-YY" FY string.
func IndianFYBounds(fy string) (time.Time, time.Time, error) {
	var startYear, endShort int
	if _, err := fmt.Sscanf(fy, "%04d-%02d", &startYear, &endShort); err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid financial year %q: expected YYYY-YY", fy)
	}
	if (startYear+1)%100 != endShort {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid financial year %q: non-consecutive years", fy)
	}
	start := time.Date(startYear, time.April, 1, 0, 0, 0, 0, istLoc)
	end := time.Date(startYear+1, time.March, 31, 23, 59, 59, 0, istLoc)
	return start, end, nil
}
