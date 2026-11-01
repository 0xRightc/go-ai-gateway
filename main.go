package main

import (
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/routers"
	"log/slog"
	"net/http"
	"time"
)

func routerMount(appCtx *appcontext.AppCtx) error {
	handler := routers.Register(appCtx)

	server := &http.Server{
		Handler:           handler,
		Addr:              "0.0.0.0:3330",
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	slog.Info("HTTP server listening", "addr", server.Addr)
	err := server.ListenAndServe()
	if err != nil {
		return fmt.Errorf("http server listen err: %w", err)
	}

	return nil
}

func main() {
	appCtx := appcontext.NewAppCtx()
	slog.Info("starting go-ai-gateway")

	defer func() {
		if err := appCtx.GormDB.CloseDB(); err != nil {
			slog.Error("failed to close db connection", "err", err)
		}

		appCtx.LogClose()
	}()

	err := routerMount(appCtx)
	if err != nil {
		slog.Error("router Mount", "error", err)
		panic(err)
	}

}
