package mcp

import (
	"encoding/json/v2"
	"fmt"
	"log/slog"
	"net/http"
)

type RPCErrorCode int

// https://www.jsonrpc.org/specification

const (
	ParseError     RPCErrorCode = -32700 // Invalid JSON
	InvalidRequest RPCErrorCode = -32600 // Invalid Request
	MethodNotFound RPCErrorCode = -32601 // Method not found
	InvalidParams  RPCErrorCode = -32602 // Invalid params
	InternalError  RPCErrorCode = -32603 // Internal JSON-RPC error
	ServerError    RPCErrorCode = -32000 // Custom server error
)

type JsonRPCError struct {
	JsonRPC string  `json:"jsonrpc"`
	ID      IDValue `json:"id"`
	Error   struct {
		Code    RPCErrorCode `json:"code"`
		Message string       `json:"message"`
	} `json:"error"`
}

type ResponseError struct {
	StatusCode int
	ID         IDValue
	Code       RPCErrorCode
	Message    string
}

func (e *ResponseError) write(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	if e.StatusCode < 200 || e.StatusCode > 599 {
		e.StatusCode = http.StatusInternalServerError
	}
	w.WriteHeader(e.StatusCode)

	if len(e.ID) == 0 {
		e.ID = IDValue(`null`)
	}

	errSchema := JsonRPCError{
		JsonRPC: "2.0",
		ID:      e.ID,
	}
	errSchema.Error.Message = e.Message
	errSchema.Error.Code = e.Code

	if err := json.MarshalWrite(w, errSchema); err != nil {
		slog.Error("mcp: JsonErrorResponse MarshalWrite", "error", err)
	}
}

func (e *ResponseError) Error() string {
	return fmt.Sprintf("JsonRPCError Code:%d: Message:%q", e.Code, e.Message)
}
