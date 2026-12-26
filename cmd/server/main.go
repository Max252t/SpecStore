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

	"github.com/Max252t/SpecStore/internal/config"
	"github.com/Max252t/SpecStore/internal/handler"
	"github.com/Max252t/SpecStore/internal/repository"
	"github.com/Max252t/SpecStore/internal/service"
	"github.com/Max252t/SpecStore/migrations"
	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	cfg, err := config.Load()
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	if err != nil {
		logger.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	gin.SetMode(gin.ReleaseMode)
	if err := run(ctx, cfg, logger, os.Args[1:]); err != nil {
		logger.Error("specstore stopped", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger, args []string) error {
	if len(args) == 1 && args[0] == "migrate" {
		return migrations.Up(cfg.DatabaseURL)
	}
	createKey := len(args) == 3 && args[0] == "api-key" && args[1] == "create"
	if len(args) != 0 && !createKey {
		return errors.New("usage: specstore [migrate | api-key create <name>]")
	}

	db, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		return errors.New("invalid PostgreSQL connection configuration")
	}
	defer db.Close()

	startup, cancel := context.WithTimeout(ctx, 10*time.Second)
	err = db.Ping(startup)
	cancel()
	if err != nil {
		return fmt.Errorf("ping PostgreSQL: %w", err)
	}
	if err := migrations.Up(cfg.DatabaseURL); err != nil {
		return err
	}
	registry := service.NewRegistry(repository.NewPostgres(db))
	if createKey {
		key, err := registry.CreateKey(ctx, args[2])
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, key)
		return err
	}

	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	server := &http.Server{
		Handler:           handler.New(logger, db.Ping, registry),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	logger.Info("HTTP server listening", "address", listener.Addr().String())

	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			return errors.Join(err, server.Close())
		}
		if err := <-done; !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}
}
