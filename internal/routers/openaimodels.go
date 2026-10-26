package routers

import (
	"go-ai-gateway/internal/appcontext"
	"net/http"
)

func openaiModels(appCtx *appcontext.AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

	})
}
