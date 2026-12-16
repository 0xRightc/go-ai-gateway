package openaiadapter

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"go-ai-gateway/internal/services/toolcalls"
	"go-ai-gateway/internal/servicescache"
	"slices"
)

type OpenAIAdapter struct {
	toolcalls.ToolCallState
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto    schemas.ResponseCompleted
	HoldData        schemas.HoldStatus
	EnableIntercept bool

	// pendingCalls stores function call IDs awaiting client outputs
	// for incremental input construction in stateful conversations.
	pendingCalls sse.PendingCallIDs
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*OpenAIAdapter, error) {
	adapter := &OpenAIAdapter{
		dto:       dto,
		appCtx:    appCtx,
		MessageID: dto.WebUIHeaders.MessageID,
	}

	adapter.LocalFuncList = appCtx.ToolCore.GetLocalToolList(provider.Openai)
	adapter.EnableIntercept = len(adapter.LocalFuncList) > 0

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

	// OpenAI Responses API does not require function_call_output items to be ordered;
	// sorting by output index here is purely for deterministic output ordering.
	resultSort := slices.SortedFunc(
		slices.Values(adapter.Local),
		func(a, b toolcalls.CollectTool) int {
			return cmp.Compare(a.Index, b.Index)
		})

	if adapter.HoldData.Mode == schemas.HoldCache {
		adapter.Local = resultSort
		servicescache.SetToolCache(adapter.ToolCallState)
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

	var calls []map[string]jsontext.Value
	var callsOutput []map[string]jsontext.Value

	for _, tool := range resultSort {
		callID, err := jsontext.AppendQuote(nil, tool.CallID)
		if err != nil {
			return schemas.Request{}, fmt.Errorf(
				"openAI adapter.GetNextFuncReq callID AppendQuote err: %w", err,
			)
		}

		resultJSON, err := jsontext.AppendQuote(nil, tool.ResultJSON)
		if err != nil {
			return schemas.Request{}, fmt.Errorf(
				"openAI adapter.GetNextFuncReq resultJSON AppendQuote err: %w", err,
			)
		}

		callsOutput = append(callsOutput, map[string]jsontext.Value{
			"type":    jsontext.Value(`"function_call_output"`),
			"call_id": callID,
			"output":  resultJSON,
		})
		if !hasRespID {
			fcID, err := jsontext.AppendQuote(nil, tool.FcID)
			if err != nil {
				return schemas.Request{}, fmt.Errorf("openAI adapter.GetNextFuncReq fcID AppendQuote err: %w", err)
			}

			toolName, err := jsontext.AppendQuote(nil, tool.Name)
			if err != nil {
				return schemas.Request{}, fmt.Errorf("openAI adapter.GetNextFuncReq toolName AppendQuote err: %w", err)
			}

			argsJSON, err := jsontext.AppendQuote(nil, tool.ArgsJSON)

			calls = append(calls, map[string]jsontext.Value{
				"type":      jsontext.Value(`"function_call"`),
				"id":        fcID,
				"call_id":   callID,
				"name":      toolName,
				"arguments": argsJSON,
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
	var parameters map[string]any

	if adapter.CompletedDto.Response.RespID != "" {
		parameters = map[string]any{
			"resp_id": adapter.CompletedDto.Response.RespID,
		}

		if len(adapter.pendingCalls) > 0 {
			parameters["pending_call_ids"] = adapter.pendingCalls
		}
	}

	return dbtables.BuilderPersistData(
		adapter.dto.WebUIHeaders,
		provider.Openai,
		adapter.CompletedDto,
		parameters,
	)
}

func (adapter *OpenAIAdapter) parseCompleted(eventMetaData sse.EventMetaData) error {
	baseCompleted, err := sse.ParseSSEEvent[schemas.ResponseCompleted](eventMetaData.Data)
	if err != nil {
		return err
	}
	// Output is not reused later in the current design, so cloning is unnecessary; revisit if reused in the future.
	adapter.CompletedDto = baseCompleted

	localAmount := len(adapter.Local)
	remoteAmount := len(adapter.Remote)

	if localAmount > 0 && remoteAmount > 0 {
		baseCompleted.Response.Output = slices.DeleteFunc(baseCompleted.Response.Output, func(item schemas.OpenaiOutputItem) bool {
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

		event := []byte("event: response.completed\ndata: ")
		event = append(event, BytesData...)
		eventMetaData.Raw = append(event, '\n', '\n')
	}

	switch {
	case localAmount == 0:
		adapter.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldNone,
			CompletedData: eventMetaData.Raw,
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
			CompletedData: eventMetaData.Raw,
		}
		return nil
	}

}

func (adapter *OpenAIAdapter) NormalizeResponse(line []byte) error {
	// Non-streaming mode does not handle complex task orchestration.
	var baseResponse schemas.ResponseCompleted

	if err := json.Unmarshal(line, &baseResponse.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(baseResponse.Response.Output, func(item schemas.OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf("OpenAI non-streaming mode does not support tool execution; please switch modes and retry")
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

	eventMetaData, err := sse.DeconstructEvent(line)
	if err != nil {
		return false, err
	}

	switch eventMetaData.Route {
	case "error":
		ErrDto, err := sse.ParseSSEEvent[OpenaiSSEError](eventMetaData.Data)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.failed":
		ErrDto, err := sse.ParseSSEEvent[OpenaiFailedError](eventMetaData.Data)
		if err != nil {
			return false, err
		}
		return false, ErrDto

	case "response.output_item.added":
		if adapter.EnableIntercept {
			return adapter.CollectAdd(eventMetaData)
		}
		return false, nil

	case "response.function_call_arguments.delta":
		if adapter.EnableIntercept {
			return adapter.CollectDelta(eventMetaData)
		}
		return false, nil

	case "response.function_call_arguments.done":
		if adapter.EnableIntercept {
			return adapter.CollectArgumentsDone(eventMetaData, provider.Openai)
		}
		return false, nil

	case "response.output_item.done":
		var isLocal func(int) bool

		if adapter.EnableIntercept {
			isLocal = adapter.IsLocalItemDone
		}

		return sse.HandleOutputItemDone(
			eventMetaData,
			&adapter.pendingCalls,
			isLocal,
		)

	case "response.completed":
		err := adapter.parseCompleted(eventMetaData)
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
	adapter.CompletedDto = schemas.ResponseCompleted{}

	adapter.Local = nil
	adapter.Remote = nil
	adapter.pendingCalls = nil

}
