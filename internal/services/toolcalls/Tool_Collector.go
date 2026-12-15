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
	// Index is the SSE event output_index rather than a locally maintained counter.
	// Gemini and Claude synthesize FcID when integrated with OpenWebUI using the format "fc_" + call_id.
	Index int

	FcID   string
	CallID string
	Name   string

	ArgsJSON   json.RawMessage
	ResultJSON json.RawMessage
}

type ToolCallState struct {
	// MessageID is the message ID supplied by OpenWebUI.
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
	// CollectDelta incrementally accumulates function call arguments.
	// For OpenAI, the final arguments in the done event are authoritative rather than these deltas.
	// Incremental accumulation is retained to validate and reuse streaming argument handling across providers like Gemini and Claude.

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
	// Fall back to accumulated delta arguments if the done event payload is invalid or missing.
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
