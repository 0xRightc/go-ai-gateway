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
	"go-ai-gateway/internal/servicesCache"
	"slices"
)

type GeminiAdapter struct {
	toolcalls.ToolCallState
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto schemas.ResponseCompleted
	HoldData     schemas.HoldStatus

	EnableIntercept bool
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
	// 当前仅支持有状态的 Gemini 工具调用续接。
	// 无状态续接需要保留并回传完整的模型输出及相关思考上下文，
	// 而 OpenWebUI 当前提供的历史消息不足以无损重建 Gemini 原生交互状态。
	//
	// 在前端具备完整的上下文回传能力，或 Gateway 实现独立的会话状态管理之前，
	// 暂不开放无状态工具调用续接，以避免上下文丢失及协议一致性问题。
	if len(g.Local) == 0 {
		return schemas.Request{}, fmt.Errorf(" Gemini unexpected empty local tool calls")
	}
	if g.CompletedDto.Response.RespID == "" {
		return schemas.Request{}, fmt.Errorf("gateway Gemini tool调用不接受无状态请求,请更改模式后重试")
	}

	g.appCtx.ToolCore.ExecuteFunc(
		&g.ToolCallState,
		g.dto.ReqCtx,
		g.dto.WebUIHeaders,
	)

	// Gemini Responses接口,并不要求func_call_output进行按序返回,靠callID锚定
	// 此为作者个人乐趣
	resultSort := slices.SortedFunc(slices.Values(g.ToolCallState.Local), func(a, b toolcalls.CollectTool) int {
		return cmp.Compare(a.Index, b.Index)
	})
	g.Local = resultSort

	if g.HoldData.Mode == schemas.HoldCache {
		servicesCache.SetToolCache(g.ToolCallState)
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
	// nonStream 不进行复杂任务调度
	var Completed schemas.ResponseCompleted

	if err := json.Unmarshal(line, &Completed.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(Completed.Response.Output, func(item schemas.OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf(" Gemini nonStream 不承载tool执行,请切换模式后重试")
	}

	g.CompletedDto = Completed

	g.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: line,
	}

	return nil
}

func (g *GeminiAdapter) InterceptEvent(line []byte) (bool, error) {
	// 最终响应处置决策完成后，停止处理后续 SSE 事件。
	// Completed 事件由 ChatFlow 在持久化及工具编排完成后统一发放。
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
		if g.EnableIntercept {
			return g.IsLocalItemDone(eventMetaData)
		}
		return false, nil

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
}
