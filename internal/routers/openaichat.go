package routers

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/routers/buildbody"
	"net/http"
)

func OpenaiChat(appCtx *appcontext.AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dto, err := buildbody.BuildOpenaiBody(appCtx, r.Body)
		_, _ = dto, err
	})
}
