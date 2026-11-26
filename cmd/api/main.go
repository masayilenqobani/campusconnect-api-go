// Command api serves the CampusConnect REST API.
//
// With CAMPUSCONNECT_DSN set (for example "user:pass@tcp(127.0.0.1:3306)/campusconnect")
// it uses MySQL; without it, it runs on an in-memory store loaded with demo data.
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

	"github.com/masayilenqobani/campusconnect-api-go/internal/campus"
	"github.com/masayilenqobani/campusconnect-api-go/internal/httpapi"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var store campus.Store
	if dsn := os.Getenv("CAMPUSCONNECT_DSN"); dsn != "" {
		db, err := campus.OpenMySQL(ctx, dsn)
		if err != nil {
			return err
		}
		defer db.Close()
		store = campus.NewMySQLStore(db)
		logger.Info("using MySQL store")
	} else {
		mem := campus.NewMemoryStore()
		if err := campus.Seed(ctx, mem); err != nil {
			return err
		}
		store = mem
		logger.Info("CAMPUSCONNECT_DSN not set: using the in-memory store with demo data")
	}

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(store, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", addr)
		errCh <- srv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
