package routers

import (
	"context"
	"crypto/subtle"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/apperror"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/mcp"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/routers/buildbody"
	"go-ai-gateway/internal/routers/compatbody"
	"net/http"
	"strings"
)

type contextKey uint8

const headerMetaKey contextKey = iota

func verifyGatewayKey(next http.Handler, key string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")

		schema, token, ok := strings.Cut(auth, " ")
		token = strings.TrimSpace(token)

		if !ok ||
			!strings.EqualFold(schema, "Bearer") ||
			token == "" ||
			subtle.ConstantTimeCompare([]byte(token), []byte(key)) != 1 {

			detail := &apperror.GatewayError{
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

func verifyHeaders(frontEndName configstore.FrontEndName, next http.Handler) http.Handler {
	headerHandler := frontend.Builders[frontEndName]
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headerMeta := headerHandler(r.Header)

		ctx := context.WithValue(r.Context(), headerMetaKey, headerMeta)

		if err := headerMeta.Validate(); err != nil {
			(&apperror.GatewayError{
				Message:    err.Error(),
				HTTPStatus: http.StatusUnauthorized,
			}).WriteError(w)
			return
		}

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bindProvider(name provider.Name, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), compatbody.ProviderNameKey, name)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func Register(appCtx *appcontext.AppCtx) http.Handler {
	frontEnd := appCtx.Settings.GetFrontEnd()

	mux := http.NewServeMux()

	mux.Handle("POST /openai/v1/responses", verifyHeaders(frontEnd.Name, ChatHandler(appCtx, buildbody.BuildOpenaiBody)))
	mux.Handle("POST /gemini/v1/responses", verifyHeaders(frontEnd.Name, ChatHandler(appCtx, buildbody.BuildGeminiBody)))
	mux.Handle("POST /claude/v1/responses", verifyHeaders(frontEnd.Name, ChatHandler(appCtx, buildbody.BuildClaudeBody)))

	mux.Handle("POST /xai/v1/responses", bindProvider(provider.Xai, verifyHeaders(frontEnd.Name, ChatHandler(appCtx, compatbody.BuildBody))))
	mux.Handle("POST /deepseek/v1/responses", bindProvider(provider.Deepseek, verifyHeaders(frontEnd.Name, ChatHandler(appCtx, compatbody.BuildBody))))

	if appCtx.Settings.GlobalConfig.Server.EnableMCP {
		mux.Handle("POST /mcp/v1", mcp.ServerHandler(appCtx))
	}

	mux.Handle("GET /openai/v1/models", modelsHandler(appCtx, provider.Openai, "/v1/models"))
	mux.Handle("GET /gemini/v1/models", modelsHandler(appCtx, provider.Gemini, "/v1beta/models"))
	mux.Handle("GET /claude/v1/models", modelsHandler(appCtx, provider.Claude, "/v1/models"))
	mux.Handle("GET /xai/v1/models", modelsHandler(appCtx, provider.Xai, "/v1/models"))
	mux.Handle("GET /deepseek/v1/models", modelsHandler(appCtx, provider.Deepseek, "/v1/models"))

	return verifyGatewayKey(mux, appCtx.GateWayKey)
}
