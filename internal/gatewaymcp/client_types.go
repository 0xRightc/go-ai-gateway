package gatewaymcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"log/slog"
)

const (
	Initialize  McpMethod = "initialize"
	Initialized McpMethod = "notifications/initialized"
	Ping        McpMethod = "ping"
	Cancelled   McpMethod = "notifications/cancelled"

	ToolsList McpMethod = "tools/list"
	ToolsCall McpMethod = "tools/call"
)

var methodMapping = map[McpMethod]struct{}{
	Initialize:  {},
	Initialized: {},
	Ping:        {},
	Cancelled:   {},
	ToolsList:   {},
	ToolsCall:   {},
}

type JsonRpcType string

func (j *JsonRpcType) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*string)(j)); err != nil {
		return fmt.Errorf("unmarshal jsonRpc: %w", err)
	}

	if *j != "2.0" {
		return fmt.Errorf("jsonRpc Invalid version")
	}

	return nil
}

type McpIDType jsontext.Value

func (m *McpIDType) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*jsontext.Value)(m)); err != nil {
		return fmt.Errorf("unmarshal McpID: %w", err)
	}

	jsonValue := (*jsontext.Value)(m)
	if jsonValue.Kind() != '"' && jsonValue.Kind() != '0' {
		return fmt.Errorf("mcp id must be a string or number")
	}

	return nil
}

type McpMethod string

func (m *McpMethod) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*string)(m)); err != nil {
		return fmt.Errorf("unmarshal method: %w", err)
	}

	if _, ok := methodMapping[*m]; !ok {
		slog.Error("McpMethod 未定义字段进入", "method", *m)
		return fmt.Errorf("unsupported method: %s", *m)
	}

	return nil
}

type VersionType string

func (v *VersionType) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*string)(v)); err != nil {
		return fmt.Errorf("unmarshal version: %w", err)
	}

	// 当前 Gateway MCP 仅实现 2025-11-25 协议。
	// Mcp 协议已更新破坏性版本 2026-07-28
	// 由于客户端由第三方维护，协议升级时间不可控，
	// 此处主动锁定版本，避免客户端升级后产生静默的协议兼容问题。
	// 待支持多版本协议后，再改为版本协商及动态路由机制。
	if *v != "2025-11-25" {
		slog.Warn("Unsupported MCP protocol version",
			"received", *v,
			"supported", "2025-11-25",
		)
		return fmt.Errorf("unsupported version: %s", *v)
	}
	return nil
}

type ParamsItem struct {
	ProtocolVersion VersionType    `json:"protocolVersion"`
	Extra           jsontext.Value `json:",embed"`
}

type ToolParams struct {
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}
type SnapToolParams ToolParams

func (t *ToolParams) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapToolParams)(t)); err != nil {
		return fmt.Errorf("unmarshal tool params: %w", err)
	}

	if t.Name == "" {
		return fmt.Errorf("tool name is required")
	}

	if len(t.Arguments) == 0 {
		t.Arguments = jsontext.Value(`{}`)
	}

	if t.Arguments.Kind() != '{' {
		return fmt.Errorf("tool arguments kind must be '{'")
	}

	return nil
}

type ClientMessage struct {
	JsonRpc JsonRpcType `json:"jsonrpc"`
	Id      McpIDType   `json:"id"`
	Method  McpMethod   `json:"method"`
	Params  ParamsItem  `json:"params"`
}
