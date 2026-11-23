package openaiAdapter

import (
	"bytes"
	"cmp"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"go-ai-gateway/internal/services/toolcalls"
	"go-ai-gateway/internal/servicesCache"
	"slices"
)

type OpenAIAdapter struct {
	toolcalls.ToolCallState
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto OpenaiCompleted
	HoldData     schemas.HoldStatus
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*OpenAIAdapter, error) {
	adapter := &OpenAIAdapter{
		dto:       dto,
		appCtx:    appCtx,
		MessageID: dto.WebUIHeaders.MessageID,
	}

	localFuncList, err := appCtx.ToolCore.GetLocalToolList(provider.Openai)
	if err != nil {
		return nil, err
	}

	adapter.LocalFuncList = localFuncList

	return adapter, nil
}

func (adapter *OpenAIAdapter) GetHoldStatus() schemas.HoldStatus {
	return adapter.HoldData
}

func (adapter *OpenAIAdapter) GetNextFuncReq() (schemas.Request, error) {
	adapter.appCtx.ToolCore.ExecuteFunc(
		&adapter.ToolCallState,
		adapter.dto.ReqCtx,
		adapter.dto.WebUIHeaders,
	)

	// openAI Responses接口,并不要求func_call_output进行按序返回
	// 此为作者个人喜好,别问为什么排序
	resultSort := slices.SortedFunc(
		slices.Values(adapter.Local),
		func(a, b toolcalls.CollectTool) int {
			return cmp.Compare(a.Index, b.Index)
		})

	if adapter.HoldData.Mode == schemas.HoldCache {
		adapter.Local = resultSort
		servicesCache.SetToolCache(adapter.ToolCallState)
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
	baseCompleted, err := sse.ParseSSEEvent[OpenaiCompleted](line)
	if err != nil {
		return err
	}

	// 在当前设计中,并不二次使用output,所以无需clone,若后续设计进行复用,需要考虑引用问题
	adapter.CompletedDto = baseCompleted

	localAmount := len(adapter.Local)
	remoteAmount := len(adapter.Remote)

	if localAmount > 0 && remoteAmount > 0 {
		baseCompleted.Response.Output = slices.DeleteFunc(baseCompleted.Response.Output, func(item OpenaiOutputItem) bool {
			if item.Type != "function_call" {
				return false
			}
			return slices.ContainsFunc(adapter.Local, func(tool toolcalls.CollectTool) bool {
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

	SSERoute, err := sse.ParseSSEEvent[OpenaiEventRoute](line)
	if err != nil {
		return false, err
	}

	switch SSERoute.EventType {
	case "error":
		ErrDto, err := sse.ParseSSEEvent[OpenaiSSEError](line)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.failed":
		ErrDto, err := sse.ParseSSEEvent[OpenaiFailedError](line)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.output_item.added":
		return adapter.CollectAdd(line)

	case "response.function_call_arguments.delta":
		return adapter.CollectDelta(line)

	case "response.function_call_arguments.done":
		return adapter.CollectArgumentsDone(line, provider.Openai)

	case "response.output_item.done":
		return adapter.IsLocalItemDone(line)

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

	adapter.Local = nil
	adapter.Remote = nil

}
