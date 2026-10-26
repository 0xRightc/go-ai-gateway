package routers

import (
	"crypto/subtle"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/exceptions"
	"net/http"
	"strings"
)

func verifyGatewayKey(next http.Handler, key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")

		schema, token, ok := strings.Cut(auth, " ")
		token = strings.TrimSpace(token)

		if !ok ||
			!strings.EqualFold(schema, "Bearer") ||
			token == "" ||
			subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {

			detail := &exceptions.GatewayError{
				Message:    "Gateway token invalid",
				Code:       "gateway_reject",
				HTTPStatus: http.StatusUnauthorized,
			}

			detail.WriteError(w)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func Register(appCtx *appcontext.AppCtx) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /openai/v1/models", openaiModels(appCtx))

	return verifyGatewayKey(mux, appCtx.GateWayKey)
}
