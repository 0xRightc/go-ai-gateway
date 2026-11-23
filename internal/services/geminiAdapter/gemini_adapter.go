package geminiAdapter

import (
	"bytes"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"go-ai-gateway/internal/services/toolcalls"
)

type GeminiAdapter struct {
	toolcalls.ToolCallState
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto CompletedTypes
	HoldData     schemas.HoldStatus
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*GeminiAdapter, error) {
	adapter := &GeminiAdapter{
		dto:       dto,
		appCtx:    appCtx,
		MessageID: dto.WebUIHeaders.MessageID,
	}

	localFuncList, err := appCtx.ToolCore.GetLocalToolList(provider.Gemini)
	if err != nil {
		return nil, err
	}
	adapter.LocalFuncList = localFuncList

	return adapter, nil
}

func (g *GeminiAdapter) InterceptEvent(line []byte) (bool, error) {
	if g.HoldData.Mode != schemas.HoldPending {
		return true, nil
	}

	if !bytes.HasPrefix(line, []byte("data:")) {
		return false, nil
	}

	SSERoute, err := sse.ParseSSEEvent[GeminiEventTypes](line)
	if err != nil {
		return false, err
	}

	switch SSERoute.EventType {
	case "error":
		errSSE, err := sse.ParseSSEEvent[GeminiError](line)
		if err != nil {
			return false, err
		}
		return false, errSSE

	case "response.output_item.added":
		return g.CollectAdd(line)

	case "response.function_call_arguments.delta":
		return g.CollectDelta(line)

	case "response.function_call_arguments.done":
		return g.CollectArgumentsDone(line, provider.Gemini)

	default:
		return false, nil
	}
}

func (g *GeminiAdapter) ReState() {
	g.HoldData = schemas.HoldStatus{}

	g.Local = nil
	g.Remote = nil
}
