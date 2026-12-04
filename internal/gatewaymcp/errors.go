package gatewaymcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"log/slog"
	"net/http"
)

type ErrorCode int

const (
	ParseError     ErrorCode = -32700
	InvalidRequest ErrorCode = -32600
	MethodNotFound ErrorCode = -32601
	InvalidParams  ErrorCode = -32602
	InternalError  ErrorCode = -32603
)

type JsonRpcError struct {
	JsonRpc string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Error   struct {
		Code    ErrorCode      `json:"code"`
		Message string         `json:"message"`
		Data    jsontext.Value `json:"data,omitzero"`
	} `json:"error"`
}

type McpErrorResponse struct {
	HttpStatusCode int

	Message string
	Code    ErrorCode
	ID      jsontext.Value
	Data    jsontext.Value
}

func (m McpErrorResponse) WriteError(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if m.HttpStatusCode < 200 || m.HttpStatusCode > 599 {
		m.HttpStatusCode = http.StatusInternalServerError
	}
	w.WriteHeader(m.HttpStatusCode)

	switch m.ID.Kind() {
	case '0', '"':

	default:
		m.ID = jsontext.Value(`null`)
	}

	err := json.MarshalWrite(w, JsonRpcError{
		JsonRpc: "2.0",
		ID:      m.ID,
		Error: struct {
			Code    ErrorCode      `json:"code"`
			Message string         `json:"message"`
			Data    jsontext.Value `json:"data,omitzero"`
		}{Code: m.Code, Message: m.Message, Data: m.Data},
	})

	if err != nil {
		slog.Error("Error marshaling jsonrpc err response:", "error", err)
	}

}
