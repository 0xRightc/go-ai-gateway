package routers

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/routers/buildbody"
	"go-ai-gateway/internal/schemas"
	"net/http"
)

func OpenaiChat(appCtx *appcontext.AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webuiCtx := schemas.BuildWebUICtx(r)
		defer func() {
			_ = r.Body.Close()
		}()

		dto, err := buildbody.BuildOpenaiBody(appCtx, r.Body, webuiCtx, r.Context())
		_ = dto
		_ = err

	})
}
