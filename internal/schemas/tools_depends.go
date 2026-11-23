package schemas

import (
	"encoding/json"
	"fmt"
	"go-ai-gateway/internal/services/sse"
	"slices"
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
	MessageID     string
	LocalFuncList []string
	ExpiresAt     time.Time

	Remote []CollectTool
	Local  []CollectTool
}

type ToolCollector ToolCallState

func (t *ToolCollector) CollectAdd(line []byte) (bool, error) {
	addedData, err := sse.ParseSSEEvent[ResponseOutputItemAdded](line)
	if err != nil {
		return false, err
	}

	if addedData.Item.Type != "function_call" {
		return false, nil
	}

	if addedData.Item.Id == "" ||
		addedData.Item.Name == "" ||
		addedData.Item.CallID == "" {
		return false, fmt.Errorf("tool item empty, item: %v", addedData)
	}

	tool := CollectTool{
		Index:  addedData.OutputIndex,
		FcID:   addedData.Item.Id,
		Name:   addedData.Item.Name,
		CallID: addedData.Item.CallID,
	}

	if !slices.Contains(t.LocalFuncList, addedData.Item.Name) {
		t.Remote = append(t.Remote, tool)
		return false, nil
	}

	t.Local = append(t.Local, tool)

	return true, nil
}
