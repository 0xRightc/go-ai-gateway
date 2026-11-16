package schemas

import (
	"encoding/json"
	"time"
)

type CollectTool struct {
	// Index 为 SSE 事件 outputIndex 非自维护索引
	// Gemini 以及 Claude 需伪造Fc_id (接入OpenWebui的情况下)
	// fake 格式为 fc_ + call_id
	Index int

	FcID   string
	CallID string
	Name   string

	ArgsJSON   json.RawMessage
	ResultJSON json.RawMessage
}

type ToolCallState struct {
	// MessageID 为OpenWebui 带入得messageID
	MessageID string
	ExpiresAt time.Time

	Remote []CollectTool
	Local  []CollectTool
}
