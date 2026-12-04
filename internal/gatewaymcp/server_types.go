package gatewaymcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/services/toolcalls"
	"log/slog"
	"net/http"
)

type ResultInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`

	Title       string         `json:"title,omitzero"`
	Description string         `json:"description,omitzero"`
	Icons       jsontext.Value `json:"icons,omitzero"`
	WebsiteUrl  string         `json:"websiteUrl,omitzero"`
}

type ServerInitialize struct {
	ProtocolVersion string         `json:"protocolVersion"`
	ServerInfo      ResultInfo     `json:"serverInfo"`
	Capabilities    jsontext.Value `json:"capabilities"`
	Instructions    string         `json:"instructions,omitzero"`
}

type ServerMessage struct {
	JsonRpc string         `json:"jsonrpc"`
	Id      jsontext.Value `json:"id"`
	Result  any            `json:"result"`
}

func writeHelper(w http.ResponseWriter, data ServerMessage) {
	w.Header().Set("Content-Type", "application/json")
	dataBytes, err := json.Marshal(data)
	if err != nil {
		McpErrorResponse{
			HttpStatusCode: http.StatusInternalServerError,
			ID:             data.Id,
			Code:           InternalError,
			Message:        fmt.Sprintf("Failed to marshal ServerMessage: %v", err),
		}.WriteError(w)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, err = w.Write(dataBytes)
	if err != nil {
		slog.Error("Failed to write ServerMessage", "error", err)
		return
	}

	return

}

func WritePing(id jsontext.Value, w http.ResponseWriter) {
	data := ServerMessage{
		JsonRpc: "2.0",
		Id:      id,
		Result:  struct{}{},
	}

	writeHelper(w, data)
}

func WriteServerMessage(id jsontext.Value, w http.ResponseWriter) {
	data := ServerMessage{
		JsonRpc: "2.0",
		Id:      id,
		Result: ServerInitialize{
			ProtocolVersion: "2025-11-25",
			Capabilities:    jsontext.Value(`{"tools":{"listChanged":false}}`),
			ServerInfo: ResultInfo{
				Name:        "Gateway MCP Server",
				Version:     "0.1.0",
				Description: "Gateway LocalTool Auxiliary Toolkit",
			},
		},
	}

	writeHelper(w, data)
}

func WriteToolsList(id jsontext.Value, w http.ResponseWriter, appCtx *appcontext.AppCtx) {
	toolsList := appCtx.ToolCore.GetMcpTools()
	data := ServerMessage{
		JsonRpc: "2.0",
		Id:      id,
		Result: map[string]any{
			"tools": toolsList,
		},
	}

	writeHelper(w, data)

}

type TextContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type ToolResult struct {
	Content []TextContent `json:"content"`
}

func ToolsExecute(
	appCtx *appcontext.AppCtx,
	ctx context.Context,
	headerMeta frontend.HeadersMeta,
	params ToolParams,
	id jsontext.Value,
	w http.ResponseWriter,
) {

	state := &toolcalls.ToolCallState{
		Local: []toolcalls.CollectTool{
			{
				Name:     params.Name,
				ArgsJSON: params.Arguments,
			},
		},
	}

	appCtx.ToolCore.ExecuteFunc(state, ctx, headerMeta)

	data := ServerMessage{
		JsonRpc: "2.0",
		Id:      id,
		Result: ToolResult{
			Content: []TextContent{
				{
					Type: "text",
					Text: string(state.Local[0].ResultJSON),
				},
			},
		},
	}

	writeHelper(w, data)
}
