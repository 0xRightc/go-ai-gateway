package openaiAdapter

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"slices"
)

type OpenAIAdapter struct {
	dto           schemas.Request
	appCtx        *appcontext.AppCtx
	LocalFuncList []string
	ToolState     schemas.ToolCallState
	CompletedDto  OpenaiCompleted
	HoldData      schemas.HoldStatus
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*OpenAIAdapter, error) {
	adapter := &OpenAIAdapter{
		dto:       dto,
		appCtx:    appCtx,
		ToolState: schemas.ToolCallState{},
	}

	localFuncList, err := appCtx.ToolCore.GetLocalToolList(provider.Openai)
	if err != nil {
		return nil, err
	}

	adapter.LocalFuncList = localFuncList

	return adapter, nil
}

func parseSSEEvent[T any](line []byte) (T, error) {
	var schema T

	data := bytes.TrimSpace(bytes.TrimPrefix(line, []byte("data:")))
	if len(data) == 0 {
		return schema, fmt.Errorf("openAi empty data")
	}

	if err := json.Unmarshal(data, &schema); err != nil {
		return schema, fmt.Errorf("parse SSE JSON: %w", err)
	}

	return schema, nil
}

func (adapter *OpenAIAdapter) parseSSEAdded(line []byte) (bool, error) {
	addedDto, err := parseSSEEvent[OpenaiSSEAdded](line)
	if err != nil {
		return false, err
	}

	if addedDto.Item.Type != "function_call" {
		return false, nil
	}

	if !slices.Contains(adapter.LocalFuncList, addedDto.Item.Name) {
		adapter.ToolState.Remote = append(adapter.ToolState.Remote, schemas.CollectTool{
			Index:  addedDto.OutputIndex,
			FcID:   addedDto.Item.Id,
			CallID: addedDto.Item.CallID,
			Name:   addedDto.Item.Name,
		})

		return false, nil
	}

	adapter.ToolState.Local = append(adapter.ToolState.Local, schemas.CollectTool{
		Index:  addedDto.OutputIndex,
		FcID:   addedDto.Item.Id,
		CallID: addedDto.Item.CallID,
		Name:   addedDto.Item.Name,
	})

	return true, nil
}

func (adapter *OpenAIAdapter) parseSSEFuncDelta(line []byte) (bool, error) {
	// parseSSEFuncDelta 增量收集 Function Call 参数。
	// OpenAI 的最终参数以done完整事件为准，此处不作为参数提取的权威来源。
	// 保留增量收集机制，用于验证并复用 Gemini、Claude 等 Provider 的流式参数处理逻辑。
	delta, err := parseSSEEvent[OpenaiDelta](line)
	if err != nil {
		return false, err
	}

	index := slices.IndexFunc(adapter.ToolState.Local, func(tool schemas.CollectTool) bool {
		return tool.Index == delta.OutputIndex
	})

	if index == -1 {
		return false, nil
	}

	tool := &adapter.ToolState.Local[index]
	tool.ArgsJSON = append(tool.ArgsJSON, delta.Delta...)

	return true, nil
}

func (adapter *OpenAIAdapter) parseSSEDone(line []byte) (bool, error) {
	// 本着既然收集不能浪费得原则，虽然大概率在openAI下，增量args永远用不上，但是这里防一手
	doneDto, err := parseSSEEvent[OpenaiFuncDone](line)
	if err != nil {
		return false, err
	}

	index := slices.IndexFunc(adapter.ToolState.Local, func(tool schemas.CollectTool) bool {
		return tool.Index == doneDto.OutputIndex
	})

	if index == -1 {
		return false, nil
	}

	var funcArgs []byte

	if doneDto.Arguments.IsValid() {
		funcArgs = doneDto.Arguments
	}

	tool := &adapter.ToolState.Local[index]

	if len(funcArgs) == 0 {
		if !tool.ArgsJSON.IsValid() {
			return false, fmt.Errorf("openAi func args 无法序列化")
		}

		funcArgs = tool.ArgsJSON
	}

	tool.ArgsJSON = funcArgs

	return true, nil
}

func (adapter *OpenAIAdapter) parseItemDone(line []byte) (bool, error) {
	doneDto, err := parseSSEEvent[OpenaiItemDone](line)
	if err != nil {
		return false, err
	}

	if doneDto.Item.Type != "function_call" {
		return false, nil
	}

	if !slices.ContainsFunc(adapter.ToolState.Local, func(tool schemas.CollectTool) bool {
		return tool.Index == doneDto.OutputIndex
	}) {
		return false, nil
	}

	return true, nil
}

func (adapter *OpenAIAdapter) parseCompleted(line []byte) (bool, error) {
	baseCompleted, err := parseSSEEvent[OpenaiCompleted](line)
	if err != nil {
		return false, err
	}

	adapter.CompletedDto = baseCompleted

	localAmount := len(adapter.ToolState.Local)
	if localAmount > 0 {
		baseCompleted.Response.Output = slices.DeleteFunc(baseCompleted.Response.Output, func(item OpenaiOutputItem) bool {
			if item.Type != "function_call" {
				return false
			}
			return slices.ContainsFunc(adapter.ToolState.Local, func(tool schemas.CollectTool) bool {
				return tool.FcID == item.ID
			})
		})
		BytesData, err := json.Marshal(baseCompleted)
		if err != nil {
			return false, err
		}
		newData := append([]byte("data:"), BytesData...)
		newData = append(newData, '\n', '\n')
		line = newData
	}

	switch remoteAmount := len(adapter.ToolState.Remote); {
	case localAmount == 0:
		adapter.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldNone,
			CompletedData: line,
		}

		return false, nil

	case remoteAmount == 0:
		adapter.HoldData = schemas.HoldStatus{
			Mode: schemas.HoldDrop,
		}

		return true, nil

	default:
		adapter.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldCache,
			CompletedData: line,
		}
		return true, nil
	}

}

func (adapter *OpenAIAdapter) InterceptEvent(line []byte) (bool, error) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return false, nil
	}

	SSERoute, err := parseSSEEvent[OpenaiEventRoute](line)
	if err != nil {
		return false, err
	}

	switch SSERoute.EventType {
	case "error":
		ErrDto, err := parseSSEEvent[OpenaiSSEError](line)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.failed":
		ErrDto, err := parseSSEEvent[OpenaiFailedError](line)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.output_item.added":
		ok, err := adapter.parseSSEAdded(line)
		if err != nil {
			return false, err
		}

		if !ok {
			return false, nil
		}

		return true, nil

	case "response.function_call_arguments.delta":
		ok, err := adapter.parseSSEFuncDelta(line)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}

		return true, nil

	case "response.function_call_arguments.done":
		ok, err := adapter.parseSSEDone(line)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}

		return true, nil

	case "response.output_item.done":
		ok, err := adapter.parseItemDone(line)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
		return true, nil

	case "response.completed":
		ok, err := adapter.parseCompleted(line)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
		return true, nil

	default:
		return false, nil

	}

}

func (adapter *OpenAIAdapter) ReState() {

}
