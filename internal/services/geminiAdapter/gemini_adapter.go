package geminiAdapter

import (
	"bytes"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
)

type GeminiAdapter struct {
	schemas.ToolCollector
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	ToolState schemas.ToolCallState

	CompletedDto CompletedTypes
	HoldData     schemas.HoldStatus
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*GeminiAdapter, error) {
	adapter := &GeminiAdapter{
		dto:    dto,
		appCtx: appCtx,
		ToolState: schemas.ToolCallState{
			MessageID: dto.WebUIHeaders.MessageID,
		},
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

	default:
		return false, nil
	}
}

func (g *GeminiAdapter) ReState() {
	g.HoldData = schemas.HoldStatus{}

	g.Local = nil
	g.Remote = nil
}
