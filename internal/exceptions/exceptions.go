package exceptions

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

type GatewayError struct {
	Message    string `json:"message"`
	Code       string `json:"code"`
	HTTPStatus int    `json:"-"`
}

func (e *GatewayError) Error() string {
	return e.Message
}

func (e *GatewayError) WriteError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")

	HTTPStatus := e.HTTPStatus
	if HTTPStatus == 0 {
		HTTPStatus = http.StatusInternalServerError
	}

	w.WriteHeader(HTTPStatus)

	err := json.NewEncoder(w).Encode(struct {
		Detail *GatewayError `json:"error"`
	}{
		Detail: e,
	})

	if err != nil {
		slog.Error("failed to write gateway error response", "error", err)
	}
}
