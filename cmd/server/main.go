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

	"github.com/11DingKing/20260826-legal-translation-go/internal/clock"
	"github.com/11DingKing/20260826-legal-translation-go/internal/config"
	"github.com/11DingKing/20260826-legal-translation-go/internal/httpapi"
	"github.com/11DingKing/20260826-legal-translation-go/internal/service"
	"github.com/11DingKing/20260826-legal-translation-go/internal/storage"
	"github.com/11DingKing/20260826-legal-translation-go/internal/worker"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("server stopped with error", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	db, err := storage.Open(rootCtx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Migrate(rootCtx); err != nil {
		return err
	}
	clk := clock.Real{}
	services := service.New(db, clk, int64(cfg.SessionTTL/time.Second))
	admin, err := services.Auth.BootstrapAdmin(rootCtx, cfg.BootstrapEmail, cfg.BootstrapPassword)
	if err != nil {
		return err
	}
	logger.Info("bootstrap identity ready", "user_id", admin.ID, "email", admin.Email)
	runner, err := worker.NewRunner(db, clk, logger, worker.Config{Poll: cfg.WorkerPoll,
		Lease: cfg.WorkerLease, Concurrency: cfg.WorkerConcurrency}, worker.DefaultHandlers(db, clk))
	if err != nil {
		return err
	}
	workerDone := make(chan error, 1)
	go func() { workerDone <- runner.Run(rootCtx) }()
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           httpapi.New(db, services, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	serverDone := make(chan error, 1)
	go func() {
		logger.Info("http server starting", "addr", cfg.Addr, "database", cfg.DatabasePath)
		serverDone <- httpServer.ListenAndServe()
	}()
	select {
	case err := <-serverDone:
		stop()
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case err := <-workerDone:
		stop()
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	case <-rootCtx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return err
	}
	select {
	case err := <-workerDone:
		if err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
	case <-shutdownCtx.Done():
		return shutdownCtx.Err()
	}
	logger.Info("server shutdown complete")
	return nil
}
