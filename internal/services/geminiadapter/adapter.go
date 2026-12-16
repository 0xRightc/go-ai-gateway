package geminiadapter

import (
	"cmp"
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

type GeminiAdapter struct {
	toolcalls.ToolCallState
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto schemas.ResponseCompleted
	HoldData     schemas.HoldStatus

	EnableIntercept bool

	// pendingCalls stores function call IDs awaiting client outputs
	// for incremental input construction in stateful conversations.
	pendingCalls sse.PendingCallIDs
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*GeminiAdapter, error) {
	adapter := &GeminiAdapter{
		dto:       dto,
		appCtx:    appCtx,
		MessageID: dto.WebUIHeaders.MessageID,
	}

	adapter.LocalFuncList = adapter.appCtx.ToolCore.GetLocalToolList(provider.Gemini)
	adapter.EnableIntercept = len(adapter.LocalFuncList) > 0

	return adapter, nil
}

func (g *GeminiAdapter) resolveCompleted(eventMetaData sse.EventMetaData) error {
	baseCompleted, err := sse.ParseSSEEvent[schemas.ResponseCompleted](eventMetaData.Data)
	if err != nil {
		return err
	}
	g.CompletedDto = baseCompleted

	remoteCount := len(g.Remote)
	localCount := len(g.Local)

	switch {
	case localCount == 0:
		g.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldNone,
			CompletedData: eventMetaData.Raw,
		}
		return nil

	case remoteCount == 0:
		g.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldDrop,
			CompletedData: eventMetaData.Raw,
		}
		return nil

	default:
		g.HoldData = schemas.HoldStatus{
			Mode:          schemas.HoldCache,
			CompletedData: eventMetaData.Raw,
		}
		return nil
	}
}

func (g *GeminiAdapter) GetNextFuncReq() (schemas.Request, error) {
	// Only stateful Gemini tool-call continuation is currently supported.
	// Stateless continuation requires preserving and replaying full model outputs and thinking context,
	// whereas OpenWebUI's message history is insufficient to losslessly reconstruct native Gemini interaction state.
	//
	// Until frontends can round-trip full context or the gateway manages independent conversation state,
	// stateless tool continuation remains disabled to prevent context loss and protocol mismatches.
	if len(g.Local) == 0 {
		return schemas.Request{}, fmt.Errorf(" Gemini unexpected empty local tool calls")
	}
	if g.CompletedDto.Response.RespID == "" {
		return schemas.Request{}, fmt.Errorf("gateway Gemini tool calls do not support stateless requests; please switch modes and retry")
	}

	g.appCtx.ToolCore.ExecuteFunc(
		&g.ToolCallState,
		g.dto.ReqCtx,
		g.dto.WebUIHeaders,
	)

	// Gemini Interactions API matches function_result items by call_id and does not require ordered results;
	// sorting by output index here is purely for deterministic ordering.
	resultSort := slices.SortedFunc(slices.Values(g.ToolCallState.Local), func(a, b toolcalls.CollectTool) int {
		return cmp.Compare(a.Index, b.Index)
	})
	g.Local = resultSort

	if g.HoldData.Mode == schemas.HoldCache {
		servicescache.SetToolCache(g.ToolCallState)
		return schemas.Request{}, nil
	}

	var newGeminiDto GeminiNativeResponse
	if err := json.Unmarshal(g.dto.Body, &newGeminiDto); err != nil {
		return schemas.Request{}, err
	}

	newGeminiDto.InteractionID = &g.CompletedDto.Response.RespID

	newGeminiDto.Input = nil
	for _, tool := range g.Local {
		newGeminiDto.Input = append(newGeminiDto.Input, GeminiNativeFuncResult{
			Type:   "function_result",
			Name:   tool.Name,
			CallID: tool.CallID,
			Result: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{
					Type: "text",
					Text: string(tool.ResultJSON),
				},
			},
		})
	}

	dataBytes, err := json.Marshal(newGeminiDto)
	if err != nil {
		return schemas.Request{}, err
	}

	g.dto.Body = dataBytes

	return g.dto, nil

}

func (g *GeminiAdapter) GetPersistData() dbtables.PersistData {
	var parameters map[string]any

	if g.CompletedDto.Response.RespID != "" {
		parameters = map[string]any{
			"interaction_id": g.CompletedDto.Response.RespID,
		}

		if len(g.pendingCalls) > 0 {
			parameters["pending_call_ids"] = g.pendingCalls
		}
	}

	return dbtables.BuilderPersistData(
		g.dto.WebUIHeaders,
		provider.Gemini,
		g.CompletedDto,
		parameters,
	)
}

func (g *GeminiAdapter) GetHoldStatus() schemas.HoldStatus {
	return g.HoldData
}

func (g *GeminiAdapter) NormalizeResponse(line []byte) error {
	// Non-streaming mode does not handle complex task orchestration.
	var Completed schemas.ResponseCompleted

	if err := json.Unmarshal(line, &Completed.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(Completed.Response.Output, func(item schemas.OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf("non-streaming Gemini mode does not support tool execution; please switch modes and retry")
	}

	g.CompletedDto = Completed

	g.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: line,
	}

	return nil
}

func (g *GeminiAdapter) InterceptEvent(line []byte) (bool, error) {
	// Stop processing subsequent SSE events once the final response disposition is decided.
	// The completed event is emitted by ChatFlow after persistence and tool orchestration finish.
	if g.HoldData.Mode != schemas.HoldPending {
		return true, nil
	}

	eventMetaData, err := sse.DeconstructEvent(line)
	if err != nil {
		return false, err
	}

	switch eventMetaData.Route {
	case "error":
		errSSE, err := sse.ParseSSEEvent[GeminiError](eventMetaData.Data)
		if err != nil {
			return false, err
		}
		return false, errSSE

	case "response.output_item.added":
		if g.EnableIntercept {
			return g.CollectAdd(eventMetaData)
		}
		return false, nil

	case "response.function_call_arguments.delta":
		if g.EnableIntercept {
			return g.CollectDelta(eventMetaData)
		}
		return false, nil

	case "response.function_call_arguments.done":
		if g.EnableIntercept {
			return g.CollectArgumentsDone(eventMetaData, provider.Gemini)
		}
		return false, nil

	case "response.output_item.done":
		var isLocal func(int) bool

		if g.EnableIntercept {
			isLocal = g.IsLocalItemDone
		}

		return sse.HandleOutputItemDone(
			eventMetaData,
			&g.pendingCalls,
			isLocal,
		)

	case "response.completed":
		err := g.resolveCompleted(eventMetaData)
		if err != nil {
			return false, err
		}
		return true, nil

	default:
		return false, nil
	}
}

func (g *GeminiAdapter) ReState() {
	g.HoldData = schemas.HoldStatus{}

	g.Local = nil
	g.Remote = nil
	g.pendingCalls = nil
}
