package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/toolruntime"
	"log/slog"
	"net/http"
)

type ServerCapabilities struct {
	Experimental struct{} `json:"experimental,omitzero"`
	Logging      struct{} `json:"logging,omitzero"`
	Completions  struct{} `json:"completions,omitzero"`
	Prompts      struct{} `json:"prompts,omitzero"`
	Resources    struct{} `json:"resources,omitzero"`
	Tools        struct {
		ListChanged bool `json:"listChanged"`
	} `json:"tools"`
	Tasks struct{} `json:"tasks,omitzero"`
}

type Implementation struct {
	Icons       []any  `json:"icons,omitzero"`
	Name        string `json:"name"`
	Title       string `json:"title,omitzero"`
	Version     string `json:"version"`
	Description string `json:"description,omitzero"`
	WebsiteUrl  string `json:"websiteUrl,omitzero"`
}

type InitializeResult struct {
	ProtocolVersion string             `json:"protocolVersion"`
	Capabilities    ServerCapabilities `json:"capabilities"`
	ServerInfo      Implementation     `json:"serverInfo"`
	Instructions    string             `json:"instructions"`
}
type ServerMessage struct {
	JsonRPC string  `json:"jsonrpc"`
	ID      IDValue `json:"id"`
	Result  any     `json:"result"`
}

func writeServerMessage(w http.ResponseWriter, id IDValue) {
	schema := ServerMessage{
		JsonRPC: "2.0",
		ID:      id,
		Result: InitializeResult{
			ProtocolVersion: "2025-11-25",
			Capabilities: ServerCapabilities{
				Tools: struct {
					ListChanged bool `json:"listChanged"`
				}{ListChanged: false},
			},
			ServerInfo: Implementation{
				Name:        "ai-gateway-mcp",
				Title:       "AI Gateway MCP Server",
				Description: "Provides tool discovery and execution through the Model Context Protocol.",
				Version:     "1.0.0",
			},
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.MarshalWrite(w, schema); err != nil {
		slog.Error("Failed to write server initializeResult response", "error", err)
	}

}

func writePingMessage(w http.ResponseWriter, id IDValue) {
	schema := ServerMessage{
		JsonRPC: "2.0",
		ID:      id,
		Result:  struct{}{},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.MarshalWrite(w, schema); err != nil {
		slog.Error("Failed to write server initializeResult response", "error", err)
	}
}

type ListToolResult struct {
	Tools []map[string]jsontext.Value `json:"tools"`
}

func writeListToolResult(
	w http.ResponseWriter,
	toolCore *toolruntime.ToolsCore,
	ID IDValue) {
	mcpToolSchema := toolCore.GetMcpTools()

	toolResult := ServerMessage{
		JsonRPC: "2.0",
		ID:      ID,
		Result: ListToolResult{
			Tools: mcpToolSchema,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.MarshalWrite(w, toolResult); err != nil {
		slog.Error("Failed to write list tool result", "error", err)
	}
}

type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type CallToolResult struct {
	Content           []ContentBlock `json:"content"`
	StructuredContent jsontext.Value `json:"structuredContent,omitzero"`
	IsError           bool           `json:"isError,omitzero"`
}

func writeCallTooResult(
	w http.ResponseWriter,
	id IDValue,
	header frontend.HeadersMeta,
	ctx context.Context,
	toolParams CallToolRequestParams,
	toolRuntime *toolruntime.ToolsCore,
) {

	result, err := toolRuntime.ExecuteTool(
		toolParams.Name,
		toolParams.Arguments,
		ctx, header,
	)

	if err != nil {
		slog.Error("mcp:Failed to execute call too", "error", err)
	}

	var text string
	if result.Kind() == '"' {
		if err := json.Unmarshal(result, &text); err != nil {
			slog.Error("mcp: failed to decode tool result", "error", err)
			text = string(result)
		}
	} else {
		text = string(result)
	}

	schema := ServerMessage{
		JsonRPC: "2.0",
		ID:      id,
		Result: CallToolResult{
			Content: []ContentBlock{
				{
					Type: "text",
					Text: text,
				},
			},
		},
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.MarshalWrite(w, schema); err != nil {
		slog.Error("mcp:Failed to write call too", "error", err)
	}

}
