// Command api serves the Dashuri REST API on Cloud Run.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"dashuri/backend/internal/adapters/googleplay"
	"dashuri/backend/internal/adapters/postgres"
	"dashuri/backend/internal/adapters/supabase"
	"dashuri/backend/internal/app"
	"dashuri/backend/internal/jobs"
	"dashuri/backend/internal/modules/economy"
	"dashuri/backend/internal/platform/clock"
	"dashuri/backend/internal/platform/config"
	"dashuri/backend/internal/platform/db"
	"dashuri/backend/internal/platform/healthping"
	"dashuri/backend/internal/platform/logging"
	"dashuri/backend/internal/wiring"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		slog.Error("config", "err", err)
		os.Exit(1)
	}
	slog.SetDefault(logging.New(cfg.Env))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var pool *pgxpool.Pool
	if cfg.DatabaseURL != "" {
		if pool, err = db.Open(ctx, cfg.DatabaseURL); err != nil {
			slog.Error("database", "err", err)
			os.Exit(1)
		}
		defer pool.Close()
	} else {
		slog.Warn("DATABASE_URL not set; /readyz will report not ready")
	}

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           withJobs(cfg, pool, app.New(cfg, pool)),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		slog.Info("listening", "port", cfg.Port, "env", cfg.Env)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	_ = srv.Shutdown(shutdown)
}

// withJobs mounts the scheduled-jobs tick (Cloud Scheduler, OIDC) and the
// request-driven sweeps around the API (docs/architecture/SCHEDULED_JOBS.md).
// Jobs live outside internal/app because they are built from it.
func withJobs(cfg config.Config, pool *pgxpool.Pool, api http.Handler) http.Handler {
	if pool == nil {
		return api
	}
	runner := jobs.Runner{
		Env: wiring.Env{
			Config: cfg, Pool: pool, Tx: db.TxManager{Pool: pool}, Rules: economy.Founder(), Clock: clock.System{},
			Realtime: supabase.Publisher{BaseURL: cfg.SupabaseURL, APIKey: cfg.RealtimeAPIKey},
			HTTP:     &http.Client{Timeout: 15 * time.Second},
			Health:   healthping.New(cfg.HealthchecksPingKey),
		},
		Claims: postgres.JobRunsRepo{Pool: pool},
		Budget: jobs.TickBudget,
	}
	h := api
	if cfg.JobsRequestSweep {
		h = jobs.Sweeper(h, runner)
	}
	if cfg.JobsTickAudience == "" {
		slog.Warn("JOBS_TICK_AUDIENCE not set; scheduled jobs only run by hand (worker)")
		return h
	}
	mux := http.NewServeMux()
	mux.Handle(jobs.TickPath, jobs.Handler(runner, &googleplay.PushVerifier{
		Audience: cfg.JobsTickAudience, Email: cfg.JobsTickServiceAccount,
	}))
	mux.Handle("/", h)
	return mux
}
