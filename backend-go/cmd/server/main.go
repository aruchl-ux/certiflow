// Command server runs the CertiFlow API.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"certiflow/backend/internal/audit"
	"certiflow/backend/internal/config"
	"certiflow/backend/internal/generator"
	"certiflow/backend/internal/handlers"
	"certiflow/backend/internal/jobs"
	"certiflow/backend/internal/storage"
	"certiflow/backend/internal/store"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "probe /health on $PORT and exit 0/1 (Docker HEALTHCHECK)")
	flag.Parse()
	if *healthcheck {
		os.Exit(probe())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "err", err)
		os.Exit(1)
	}
}

func probe() int {
	port := os.Getenv("PORT")
	if port == "" {
		port = "3001"
	}
	c := http.Client{Timeout: 2 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}

func run(log *slog.Logger) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	objects := storage.New(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey, &http.Client{Timeout: 30 * time.Second})
	runner := jobs.NewRunner(cfg.DocgenConcurrency, 100, 60*time.Second, log)
	h := handlers.NewRouter(&handlers.Deps{
		Config:    cfg,
		Store:     st,
		Audit:     audit.New(st, log),
		Generator: generator.New(st, objects, log),
		Jobs:      runner,
		Objects:   objects,
		Log:       log,
	})

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      90 * time.Second, // bulk import of a few hundred rows
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		log.Info("listening", "port", cfg.Port, "env", cfg.Env)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		stop() // a second signal now kills the process immediately
		log.Info("shutting down")
	}
	httpCtx, cancelHTTP := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelHTTP()
	if err := srv.Shutdown(httpCtx); err != nil {
		log.Error("http shutdown timed out or failed", "phase", "http", "err", err)
	}
	jobsCtx, cancelJobs := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancelJobs()
	if err := runner.Shutdown(jobsCtx); err != nil {
		log.Error("background jobs did not finish", "phase", "jobs", "err", err)
	}
	return nil
}
