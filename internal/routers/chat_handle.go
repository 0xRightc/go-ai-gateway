package routers

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/apperror"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/routers/buildbody"
	"go-ai-gateway/internal/services/chatflow"
	"io"
	"log/slog"
	"net/http"
)

func ChatHandler(appCtx *appcontext.AppCtx, buildBodyHandler buildbody.BodyBuilder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			_ = r.Body.Close()
		}()

		webuiCtx, ok := r.Context().Value(headerMetaKey).(frontend.HeadersMeta)
		if !ok {
			(&apperror.GatewayError{
				Message:    "Request metadata is missing or has an invalid type",
				Code:       "gateway_internal_invariant",
				HTTPStatus: http.StatusInternalServerError,
			}).WriteError(w)
			return
		}

		dto, err := buildBodyHandler(appCtx, r.Body, webuiCtx, r.Context())
		if err != nil {
			(&apperror.GatewayError{
				Message:    err.Error(),
				Code:       "gateway_buildbody_error",
				HTTPStatus: http.StatusBadRequest,
			}).WriteError(w)
			return
		}

		chatFlow, err := chatflow.NewChatFlow(appCtx, r.Context(), dto)
		if err != nil {
			slog.Error("failed to initialize ChatFlow",
				"error", err,
				"provider", dto.Provider,
			)
			(&apperror.GatewayError{
				Message:    err.Error(),
				Code:       "gateway_chatFlow_error",
				HTTPStatus: http.StatusBadRequest,
			}).WriteError(w)
			return
		}

		flowResp, err := chatFlow.Run()
		if err != nil {
			slog.Error("ChatFlow Run Error",
				"error", err,
				"provider", dto.Provider)

			(&apperror.GatewayError{
				Message:    err.Error(),
				Code:       "gateway_chatFlow_error",
				HTTPStatus: http.StatusBadRequest,
			}).WriteError(w)
			return
		}

		defer func() {
			_ = flowResp.Body.Close()
		}()

		w.Header().Set("Content-Type", flowResp.ContentType)

		_, err = io.Copy(w, flowResp.Body)

		if err != nil {
			slog.Error("io.Copy Error", "error", err, "provider", dto.Provider)
		}
	})
}
