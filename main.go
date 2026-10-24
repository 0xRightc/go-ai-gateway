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
		Addr:              "127.0.0.1:3330",
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	slog.Info("HTTP server listening", "addr", server.Addr)
	err := server.ListenAndServe()
	if err != nil {
		return fmt.Errorf("http server listen err: \n%w", err)
	}

	return nil
}

func main() {
	appCtx := appcontext.NewAppCtx()
	slog.Info("starting go-ai gateway")
	defer appCtx.LogClose()

	err := routerMount(appCtx)
	if err != nil {
		slog.Error("router Mount", "error", err)
		panic(err)
	}

}
