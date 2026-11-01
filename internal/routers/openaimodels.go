package routers

import (
	"encoding/json/v2"
	"errors"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/exceptions"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"log/slog"
	"net/http"
)

func openaiModels(appCtx *appcontext.AppCtx) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		schema := schemas.Request{
			Method:   http.MethodGet,
			Path:     "/v1/models",
			Stream:   false,
			Provider: provider.Openai,
			ReqCtx:   r.Context(),
		}

		filterRole := appCtx.Settings.FilterRoles[provider.Openai]

		modelsData, err := appCtx.HandlerModels.GetModels(schema, filterRole)
		if err != nil {
			if gatewayErr, ok := errors.AsType[*exceptions.GatewayError](err); ok {
				gatewayErr.WriteError(w)
				return
			}

			(&exceptions.GatewayError{
				Message:    err.Error(),
				Code:       "Gateway_config_error",
				HTTPStatus: http.StatusBadGateway,
			}).WriteError(w)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)

		if err := json.MarshalWrite(w, modelsData); err != nil {
			slog.Error("OpenAI models json marshal error", slog.String("err", err.Error()))
		}
	})
}
