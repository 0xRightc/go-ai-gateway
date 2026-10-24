package routers

import (
	"crypto/subtle"
	"go-ai-gateway/internal/appcontext"
	"net/http"
	"strings"
)

func verifyHeaderMW(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		handler.ServeHTTP(w, r)
	})
}

func verifyKeyMw(handler http.Handler, authKey string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")

		scheme, token, ok := strings.Cut(auth, " ")
		token = strings.TrimSpace(token)

		if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" {
			http.Error(w, "Missing Authorization header", http.StatusUnauthorized)
			return
		}

		if subtle.ConstantTimeCompare([]byte(authKey), []byte(token)) != 1 {
			http.Error(w, "Missing Authorization header", http.StatusUnauthorized)
			return
		}

		handler.ServeHTTP(w, r)
	})
}

func exceptionHandler(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

	})
}

func Register(appCtx *appcontext.AppCtx) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("GET /openai/v1/models", verifyHeaderMW(openaiModes(appCtx)))

	return exceptionHandler(verifyKeyMw(mux, appCtx.GateWayKey))
}
