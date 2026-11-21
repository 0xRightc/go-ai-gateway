package routers

import (
	"crypto/subtle"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/exceptions"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/routers/buildbody"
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

func verifyHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-OpenWebui-User-Id") == "" ||
			r.Header.Get("x-openwebui-chat-id") == "" ||
			r.Header.Get("x-openwebui-message-id") == "" {

			(&exceptions.GatewayError{
				Message: `                
                "OpenWebUI 请求头缺失关键字段，请检查以下配置："
                "1. Docker Compose：ENABLE_FORWARD_USER_INFO_HEADERS=true"
                "2. OpenWebUI 自定义转发请求头："
                "   X-OpenWebUI-Task: {{TASK}}"
                "   X-OpenWebUI-Message-Id: {{MESSAGE_ID}}"
                "   X-OpenWebUI-Parent-Message-Id: {{USER_MESSAGE_PARENT_ID}}"`,
				Code:       "gateway_reject",
				HTTPStatus: http.StatusUnauthorized,
			}).WriteError(w)

			return
		}

		next.ServeHTTP(w, r)
	})
}

func Register(appCtx *appcontext.AppCtx) http.Handler {
	mux := http.NewServeMux()

	mux.Handle("POST /openai/v1/responses", verifyHeaders(ChatHandler(appCtx, buildbody.BuildOpenaiBody)))
	mux.Handle("POST /gemini/v1/responses", verifyHeaders(ChatHandler(appCtx, buildbody.BuildGeminiBody)))

	mux.Handle("GET /openai/v1/models", modelsHandler(appCtx, provider.Openai, "/v1/models"))
	mux.Handle("GET /gemini/v1/models", modelsHandler(appCtx, provider.Gemini, "/v1beta/models"))

	return verifyGatewayKey(mux, appCtx.GateWayKey)
}
