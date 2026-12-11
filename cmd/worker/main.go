package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"github.com/vijendrapratap/finos/internal/ledger"
	"github.com/vijendrapratap/finos/internal/platform/config"
	platformdb "github.com/vijendrapratap/finos/internal/platform/db"
)

// AuditChainVerifyArgs schedules an asynchronous MCA Rule 3(1) hash-chain audit check for a tenant.
type AuditChainVerifyArgs struct {
	TenantID      uuid.UUID `json:"tenant_id"`
	FinancialYear string    `json:"financial_year"`
}

func (AuditChainVerifyArgs) Kind() string { return "audit_chain_verify" }

type AuditVerifyWorker struct {
	river.WorkerDefaults[AuditChainVerifyArgs]
	service *ledger.Service
	logger  *slog.Logger
}

func (w *AuditVerifyWorker) Work(ctx context.Context, job *river.Job[AuditChainVerifyArgs]) error {
	report, err := w.service.VerifyAuditHashChain(ctx, job.Args.TenantID, job.Args.FinancialYear)
	if err != nil {
		return err
	}
	if !report.Valid {
		w.logger.Error("mca_audit_chain_verification_failed",
			slog.String("tenant_id", job.Args.TenantID.String()),
			slog.String("fy", job.Args.FinancialYear),
			slog.String("reason", report.FailureReason),
		)
		return errors.New("audit hash chain verification failed: " + report.FailureReason)
	}
	w.logger.Info("mca_audit_chain_verified",
		slog.String("tenant_id", job.Args.TenantID.String()),
		slog.String("fy", job.Args.FinancialYear),
		slog.Int64("rows_checked", report.TotalChecked),
		slog.String("head_hash", report.HeadHash),
	)
	return nil
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("load_config_failed", slog.Any("err", err))
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := platformdb.NewPool(ctx, cfg.DatabaseURL)
	if err != nil {
		logger.Error("db_connect_failed", slog.Any("err", err))
		os.Exit(1)
	}
	defer pool.Close()

	ledgerSvc := ledger.NewService(pool)
	workers := river.NewWorkers()
	river.AddWorker(workers, &AuditVerifyWorker{service: ledgerSvc, logger: logger})

	riverClient, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Queues: map[string]river.QueueConfig{
			river.QueueDefault: {MaxWorkers: 10},
		},
		Workers: workers,
	})
	if err != nil {
		logger.Error("river_client_init_failed", slog.Any("err", err))
		os.Exit(1)
	}

	if err := riverClient.Start(ctx); err != nil {
		logger.Error("river_start_failed", slog.Any("err", err))
		os.Exit(1)
	}
	logger.Info("finos_worker_started")

	<-ctx.Done()
	logger.Info("finos_worker_shutting_down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := riverClient.Stop(shutdownCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		logger.Error("river_stop_error", slog.Any("err", err))
	}
}
