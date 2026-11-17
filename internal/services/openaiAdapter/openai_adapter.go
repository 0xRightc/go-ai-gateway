package openaiAdapter

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/servicesCache"
	"log/slog"
	"slices"
)

type OpenAIAdapter struct {
	dto           schemas.Request
	appCtx        *appcontext.AppCtx
	LocalFuncList []string

	ToolState    schemas.ToolCallState
	CompletedDto OpenaiCompleted
	HoldData     schemas.HoldStatus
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

	if adapter.ToolState.MessageID == "" {
		adapter.ToolState.MessageID = adapter.dto.WebUIHeaders.MessageID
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

	var funcArgs jsontext.Value

	if doneDto.Arguments.IsValid() {
		raw, err := jsontext.AppendUnquote(nil, doneDto.Arguments)
		if err != nil {
			slog.Error("parse SSE JSON fail AppendUnquote", "provider", adapter.dto.Provider, "err", err)

		} else {
			funcArgs = raw
		}
	}

	tool := &adapter.ToolState.Local[index]
	if !funcArgs.IsValid() {
		slog.Error("funcArgs JSON fail", "provider", adapter.dto.Provider, "data", string(funcArgs))
		if !tool.ArgsJSON.IsValid() {
			return false, fmt.Errorf("invalid json format")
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

func (adapter *OpenAIAdapter) GetHoldStatus() schemas.HoldStatus {
	return adapter.HoldData
}

func (adapter *OpenAIAdapter) GetNextFuncReq() (schemas.Request, error) {
	adapter.appCtx.ToolCore.ExecuteFunc(
		&adapter.ToolState,
		adapter.dto.ReqCtx,
		adapter.dto.WebUIHeaders,
	)

	// openAI Responses接口,并不要求func_call_output进行按序返回
	// 此为作者个人喜好,别问为什么排序
	resultSort := slices.SortedFunc(
		slices.Values(adapter.ToolState.Local),
		func(a, b schemas.CollectTool) int {
			return cmp.Compare(a.Index, b.Index)
		})

	if adapter.HoldData.Mode == schemas.HoldCache {
		adapter.ToolState.Local = resultSort
		servicesCache.SetToolCache(adapter.ToolState)
		return schemas.Request{}, nil
	}

	var newRespDto schemas.OpenAIRespDTO
	if err := json.Unmarshal(adapter.dto.Body, &newRespDto); err != nil {
		return schemas.Request{}, fmt.Errorf("openAI adapter.GetNextFuncReq Unmarshal err: %w", err)
	}

	respID := adapter.CompletedDto.Response.RespID
	hasRespID := respID != ""

	if hasRespID {
		newRespDto.RespID = &respID
	} else {
		newRespDto.RespID = nil
	}

	var calls []map[string]any
	var callsOutput []map[string]any

	for _, tool := range resultSort {
		callsOutput = append(callsOutput, map[string]any{
			"type":    "function_call_output",
			"call_id": tool.CallID,
			"output":  string(tool.ResultJSON),
		})
		if !hasRespID {
			calls = append(calls, map[string]any{
				"type":      "function_call",
				"id":        tool.FcID,
				"call_id":   tool.CallID,
				"name":      tool.Name,
				"arguments": string(tool.ArgsJSON),
			})
		}
	}

	calls = append(calls, callsOutput...)

	if !hasRespID {
		calls = append(newRespDto.Input, calls...)
	}

	newRespDto.Input = calls

	bodyBytes, err := json.Marshal(newRespDto)
	if err != nil {
		return schemas.Request{}, fmt.Errorf("openAI adapter.GetNextFuncReq bodyBytes Marshal err: %w", err)
	}

	adapter.dto.Body = bodyBytes

	return adapter.dto, nil
}

func (adapter *OpenAIAdapter) GetPersistData() dbtables.PersistData {

	webuiHeader := adapter.dto.WebUIHeaders
	response := adapter.CompletedDto.Response

	persistData := dbtables.PersistData{
		Usage: &dbtables.UserUsage{
			UserID:       webuiHeader.UserID,
			ChatID:       webuiHeader.ChatID,
			Model:        cmp.Or(response.Model, "unknown"),
			InputTokens:  response.Usage.InputTokens,
			OutputTokens: response.Usage.OutputTokens,
			TotalTokens:  response.Usage.TotalTokens,
		},
	}

	if response.RespID != "" {
		persistData.Record = &dbtables.ChatRecord{
			ChatID:      webuiHeader.ChatID,
			UserID:      webuiHeader.UserID,
			Provider:    provider.Openai,
			Model:       cmp.Or(response.Model, "unknown"),
			TotalTokens: response.Usage.TotalTokens,
			Parameters: map[string]any{
				"resp_id": response.RespID,
			},
		}
	}

	return persistData

}

func (adapter *OpenAIAdapter) parseCompleted(line []byte) error {
	baseCompleted, err := parseSSEEvent[OpenaiCompleted](line)
	if err != nil {
		return err
	}

	// 在当前设计中,并不二次使用output,所以无需clone,若后续设计进行复用,需要考虑引用问题
	adapter.CompletedDto = baseCompleted

	localAmount := len(adapter.ToolState.Local)
	remoteAmount := len(adapter.ToolState.Remote)

	if localAmount > 0 && remoteAmount > 0 {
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
			return err
		}
		newData := append([]byte("data:"), BytesData...)
		newData = append(newData, '\n', '\n')
		line = newData
	}

	switch {
	case localAmount == 0:
		line = append(line, '\n')
		adapter.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldNone,
			CompletedData: line,
		}

		return nil

	case remoteAmount == 0:
		adapter.HoldData = schemas.HoldStatus{
			Mode: schemas.HoldDrop,
		}

		return nil

	default:
		adapter.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldCache,
			CompletedData: line,
		}
		return nil
	}

}

func (adapter *OpenAIAdapter) NormalizeResponse(line []byte) error {
	// nonStream 不进行复杂任务调度
	var baseResponse OpenaiCompleted

	if err := json.Unmarshal(line, &baseResponse.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(baseResponse.Response.Output, func(item OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf("openAI nonStream 不承载tool执行,请切换模式后重试")
	}

	adapter.CompletedDto = baseResponse

	adapter.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: line,
	}

	return nil
}

func (adapter *OpenAIAdapter) InterceptEvent(line []byte) (bool, error) {
	if adapter.HoldData.Mode != schemas.HoldPending {
		return true, nil
	}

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
		err := adapter.parseCompleted(line)
		if err != nil {
			return false, err
		}
		return true, nil

	default:
		return false, nil

	}

}

func (adapter *OpenAIAdapter) ReState() {
	adapter.HoldData = schemas.HoldStatus{}
	adapter.CompletedDto = OpenaiCompleted{}
	adapter.ToolState = schemas.ToolCallState{}
}
