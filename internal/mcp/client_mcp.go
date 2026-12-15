package mcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
)

type MethodMcp string

const (
	Initialize  MethodMcp = "initialize"
	Initialized MethodMcp = "notifications/initialized"
	Ping        MethodMcp = "ping"
	Cancelled   MethodMcp = "notifications/cancelled"

	ToolsList MethodMcp = "tools/list"
	ToolsCall MethodMcp = "tools/call"
)

var methodMapping = map[MethodMcp]struct{}{
	Initialize:  {},
	Initialized: {},
	Ping:        {},
	Cancelled:   {},
	ToolsList:   {},
	ToolsCall:   {},
}

type IDValue jsontext.Value

func (id *IDValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*jsontext.Value)(id)); err != nil {
		return fmt.Errorf("mcp: failed to unmarshal id: %w", err)
	}

	jsonValue := (*jsontext.Value)(id)
	if jsonValue.Kind() != '"' && jsonValue.Kind() != '0' {
		return fmt.Errorf("mcp: malformed id value, id_kind: %q", jsonValue.Kind())
	}

	return nil
}

func (id *IDValue) MarshalJSONTo(enc *jsontext.Encoder) error {
	return enc.WriteValue(jsontext.Value(*id))
}

type VersionValue string

func (v *VersionValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*string)(v)); err != nil {
		return fmt.Errorf("mcp: failed to unmarshal version: %w", err)
	}

	// The gateway MCP server currently implements only protocol version 2025-11-25.
	// The MCP specification introduced breaking changes in 2026-07-28.
	// Because clients are maintained by third parties on unpredictable upgrade schedules,
	// we pin the version explicitly to avoid silent compatibility issues.
	// Switch to version negotiation and dynamic routing once multi-version support is added.
	if *v != "2025-11-25" {
		slog.Warn("Unsupported MCP protocol version",
			"received", *v,
			"supported", "2025-11-25",
		)
		return fmt.Errorf("mcp: malformed version value, version: %q", *v)
	}

	return nil
}

func (m *MethodMcp) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*string)(m)); err != nil {
		return fmt.Errorf("mcp: failed to unmarshal method: %w", err)
	}
	if _, ok := methodMapping[*m]; !ok {
		slog.Error("mcp: unsupported method", "method", *m)
		return fmt.Errorf("mcp: malformed method, missing %q", *m)
	}

	return nil
}

type ClientParams struct {
	ProtocolVersion VersionValue   `json:"protocolVersion"`
	ParamsExtra     jsontext.Value `json:",embed"`
}
type ClientMessage struct {
	JsonRPC string       `json:"jsonrpc"`
	Id      IDValue      `json:"id"`
	Method  MethodMcp    `json:"method"`
	Params  ClientParams `json:"params"`
}

func ParseClientMessage(body io.ReadCloser) (ClientMessage, error) {
	schema, err := ParserHandler[ClientMessage](body)
	if err != nil {
		return ClientMessage{}, fmt.Errorf("mcp: failed to parse client message: %w", err)
	}

	if schema.JsonRPC != "2.0" {
		return ClientMessage{}, fmt.Errorf("mcp: malformed client message, expected \"2.0\"")
	}

	return schema, nil
}

type CallToolRequestParams struct {
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}
type SnapCallToolRequestParams CallToolRequestParams

func (c *CallToolRequestParams) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapCallToolRequestParams)(c)); err != nil {
		return fmt.Errorf("mcp: failed to unmarshal call tool request params: %w", err)
	}

	if c.Name == "" {
		return fmt.Errorf("mcp: tool name is required")
	}

	if c.Arguments == nil {
		c.Arguments = jsontext.Value(`{}`)
	} else if c.Arguments.Kind() != '{' {
		return fmt.Errorf("mcp: tool arguments must be a JSON object")
	}

	return nil
}

func parserCallToolArgs(data jsontext.Value) (CallToolRequestParams, error) {
	schema, err := ParserHandler[CallToolRequestParams](data)
	if err != nil {
		return CallToolRequestParams{}, fmt.Errorf("mcp: failed to parse call tool args: %w", err)
	}

	return schema, nil
}
