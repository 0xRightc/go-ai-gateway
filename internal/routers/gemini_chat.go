package routers

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/routers/buildbody"
	"go-ai-gateway/internal/schemas"
	"net/http"
)

func GeminiChat(ctx *appcontext.AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			_ = r.Body.Close()
		}()

		webuiCtx := schemas.BuildWebUICtx(r)

		_, _ = buildbody.BuildGeminiBody(ctx, r.Body, webuiCtx, r.Context())

	})
}
