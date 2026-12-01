package toolcalls

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"log/slog"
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

func (t *ToolCallState) CollectAdd(eventMetaData sse.EventMetaData) (bool, error) {
	addedData, err := sse.ParseSSEEvent[schemas.ResponseOutputItemAdded](eventMetaData.Data)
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

func (t *ToolCallState) CollectDelta(eventMetaData sse.EventMetaData) (bool, error) {
	// parseSSEFuncDelta 增量收集 Function Call 参数。
	// OpenAI 的最终参数以done完整事件为准，此处不作为参数提取的权威来源。
	// 保留增量收集机制，用于验证并复用 Gemini、Claude 等 Provider 的流式参数处理逻辑。

	delta, err := sse.ParseSSEEvent[schemas.ResponseFuncCallArgumentsDelta](eventMetaData.Data)
	if err != nil {
		return false, err
	}

	index := slices.IndexFunc(t.Local, func(tool CollectTool) bool {
		return tool.Index == delta.OutputIndex
	})

	if index == -1 {
		return false, nil
	}

	tool := &t.Local[index]
	tool.ArgsJSON = append(tool.ArgsJSON, delta.Delta...)

	return true, nil
}

func (t *ToolCallState) CollectArgumentsDone(eventMetaData sse.EventMetaData, provider provider.Name) (bool, error) {
	// 本着既然收集不能浪费得原则，虽然大概率在openAI下，增量args永远用不上，但是这里防一手
	doneDto, err := sse.ParseSSEEvent[schemas.ResponseFuncCallDone](eventMetaData.Data)
	if err != nil {
		return false, err
	}

	index := slices.IndexFunc(t.Local, func(tool CollectTool) bool {
		return tool.Index == doneDto.OutputIndex
	})

	if index == -1 {
		return false, nil
	}

	var funcArgs jsontext.Value

	if doneDto.Arguments.IsValid() {
		raw, err := jsontext.AppendUnquote(nil, doneDto.Arguments)

		if err != nil {
			slog.Error("parse SSE JSON fail AppendUnquote", "provider", provider, "err", err)

		} else {
			funcArgs = raw
		}
	}

	tool := &t.Local[index]
	if !funcArgs.IsValid() {
		slog.Error("funcArgs JSON fail", "provider", provider, "data", string(funcArgs))
		if !tool.ArgsJSON.IsValid() {
			return false, fmt.Errorf("invalid json format")
		}
		funcArgs = tool.ArgsJSON
	}

	tool.ArgsJSON = funcArgs

	return true, nil
}

func (t *ToolCallState) IsLocalItemDone(eventMetaData sse.EventMetaData) (bool, error) {
	doneDto, err := sse.ParseSSEEvent[schemas.ResponseItemDone](eventMetaData.Data)
	if err != nil {
		return false, err
	}

	if doneDto.Item.Type != "function_call" {
		return false, nil
	}

	if !slices.ContainsFunc(t.Local, func(tool CollectTool) bool {
		return tool.Index == doneDto.OutputIndex
	}) {
		return false, nil
	}

	return true, nil
}
