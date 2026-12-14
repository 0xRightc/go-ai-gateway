package main

import (
	"context"
	"errors"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/routers"
	"go-ai-gateway/internal/servicescache"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

func routerMount(appCtx *appcontext.AppCtx) *http.Server {
	handler := routers.Register(appCtx)

	server := &http.Server{
		Handler:           handler,
		Addr:              appCtx.Settings.GetAddr(),
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	return server
}

func main() {
	slog.Info("starting GAIG")
	var wg sync.WaitGroup
	sigCtx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	slog.Info("initializing application context")
	appCtx, err := appcontext.NewAppCtx()
	if err != nil {
		slog.Error("application initialization failed", "err", err)
		return
	}
	defer appCtx.SafeCloser()

	server := routerMount(appCtx)
	errChan := make(chan error, 1)

	slog.Info("starting HTTP server", "addr", server.Addr)
	go func() {
		errChan <- server.ListenAndServe()
	}()

	wg.Go(func() {
		servicescache.StartClearUpToolCache(sigCtx)
	})

	dbClearHandler := appCtx.GormDB.DBClearUp(sigCtx, appCtx.Settings.GlobalConfig.ProviderMap)
	if dbClearHandler != nil {
		wg.Go(dbClearHandler)
	}

	select {
	case <-sigCtx.Done():
		slog.Info("shutdown signal received")

	case err := <-errChan:
		if !errors.Is(err, http.ErrServerClosed) {
			slog.Error("HTTP server failed", "err", err)
		}
	}
	stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	slog.Info("initiating graceful shutdown", "timeout", 10*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		slog.Error("graceful shutdown failed", "err", err)

		if err := server.Close(); err != nil {
			slog.Error("force shutdown failed", "err", err)
		}
	}

	wg.Wait()

}
