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

func modelsHandler(appCtx *appcontext.AppCtx, name provider.Name, path string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		schema := schemas.Request{
			Method:   http.MethodGet,
			Path:     path,
			Stream:   false,
			Provider: name,
			ReqCtx:   r.Context(),
		}

		config := appCtx.Settings.GetProviderConfig(name)
		modelsData, err := appCtx.HandlerModels.GetModels(schema, config.Models)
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
			slog.Error("models json marshal error", slog.String("err", err.Error()), "provider", name)
		}
	})
}
