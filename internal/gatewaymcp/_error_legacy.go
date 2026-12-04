package gatewaymcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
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

type McpErrorResponse interface {
	error
	WriteResponseError(w http.ResponseWriter)
}

type JsonRpcError struct {
	JsonRpc string         `json:"jsonrpc"`
	Id      jsontext.Value `json:"id"`
	Error   struct {
		Code    ErrorCode      `json:"code"`
		Message string         `json:"message"`
		Data    jsontext.Value `json:"data,omitzero"`
	} `json:"error"`
}

type McpResponseError struct {
	HttpStatus int

	JsonRpcStatus ErrorCode
	McpId         jsontext.Value
	Message       string

	Data jsontext.Value
}

func (e McpResponseError) Error() string {
	return fmt.Sprintf(
		"mcp response error, message: %s, mcpID: %q, data: %s",
		e.Message, e.McpId, e.Data,
	)
}

func (e McpResponseError) write(w http.ResponseWriter) {
	switch e.McpId.Kind() {
	case '"', '0':

	default:
		e.McpId = jsontext.Value(`null`)
	}

	if e.HttpStatus < 200 || e.HttpStatus > 599 {
		e.HttpStatus = http.StatusInternalServerError
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.HttpStatus)

	if err := json.MarshalWrite(w, JsonRpcError{
		JsonRpc: "2.0",
		Id:      e.McpId,
		Error: struct {
			Code    ErrorCode      `json:"code"`
			Message string         `json:"message"`
			Data    jsontext.Value `json:"data,omitzero"`
		}{
			Code:    e.JsonRpcStatus,
			Data:    e.Data,
			Message: e.Message,
		},
	}); err != nil {
		slog.Error("McpResponseError json marshal error", "error", err)
	}
}

type McpMethodNotFoundError struct {
	McpResponseError
}

func (m McpMethodNotFoundError) WriteResponseError(w http.ResponseWriter) {
	m.HttpStatus = http.StatusNotFound
	m.JsonRpcStatus = MethodNotFound
	m.write(w)
}

type McpParseError struct {
	McpResponseError
}

func (m McpParseError) WriteResponseError(w http.ResponseWriter) {
	m.HttpStatus = http.StatusBadRequest
	m.JsonRpcStatus = ParseError
	m.write(w)
}

type McpInvalidParamsError struct {
	McpResponseError
}

func (m McpInvalidParamsError) WriteResponseError(w http.ResponseWriter) {
	m.HttpStatus = http.StatusBadRequest
	m.JsonRpcStatus = InvalidParams
	m.write(w)
}

type McpInvalidRequestError struct {
	McpResponseError
}

func (m McpInvalidRequestError) WriteResponseError(w http.ResponseWriter) {
	m.HttpStatus = http.StatusBadRequest
	m.JsonRpcStatus = InvalidRequest
	m.write(w)
}

type McpInternalError struct {
	McpResponseError
}

func (m McpInternalError) WriteResponseError(w http.ResponseWriter) {
	m.HttpStatus = http.StatusInternalServerError
	m.JsonRpcStatus = InternalError
	m.write(w)
}
