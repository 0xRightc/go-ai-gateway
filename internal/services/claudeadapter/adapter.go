package claudeadapter

import (
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"slices"
)

type ClaudeAdapter struct {
	dto          schemas.Request
	HoldData     schemas.HoldStatus
	CompletedDto schemas.ResponseCompleted
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*ClaudeAdapter, error) {
	adapter := &ClaudeAdapter{
		dto: dto,
	}
	return adapter, nil
}

func (c *ClaudeAdapter) resolveCompleted(eventMetaData sse.EventMetaData) error {
	completed, err := sse.ParseSSEEvent[schemas.ResponseCompleted](eventMetaData.Data)
	if err != nil {
		return fmt.Errorf("claude_adapter: failed to parse completed event: %w", err)
	}
	c.CompletedDto = completed

	c.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: eventMetaData.Raw,
	}
	return nil
}

func (c *ClaudeAdapter) GetHoldStatus() schemas.HoldStatus {
	return c.HoldData
}

func (c *ClaudeAdapter) GetPersistData() dbtables.PersistData {
	// Reserved for future stateful support; no parameters are currently persisted.
	//var parameters map[string]any
	//if c.CompletedDto.Response.RespID != "" {
	//	parameters = nil
	//}

	return dbtables.BuilderPersistData(
		c.dto.WebUIHeaders,
		provider.Claude,
		c.CompletedDto,
		nil,
	)

}
func (c *ClaudeAdapter) GetNextFuncReq() (schemas.Request, error) {
	return schemas.Request{}, fmt.Errorf(
		"claude_adapter: internal tool orchestration is not supported",
	)
}

func (c *ClaudeAdapter) NormalizeResponse(line []byte) error {
	var Completed schemas.ResponseCompleted

	if err := json.Unmarshal(line, &Completed.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(Completed.Response.Output, func(item schemas.OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf("claude non-streaming mode does not support tool execution; please switch modes and retry")
	}

	c.CompletedDto = Completed

	c.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: line,
	}

	return nil
}

func (c *ClaudeAdapter) InterceptEvent(event []byte) (bool, error) {
	if c.HoldData.Mode != schemas.HoldPending {
		return true, nil
	}

	eventMeta, err := sse.DeconstructEvent(event)
	if err != nil {
		return false, err
	}

	switch eventMeta.Route {
	case "error":
		sseErr, err := sse.ParseSSEEvent[ClaudeError](eventMeta.Data)
		if err != nil {
			return false, err
		}
		return false, sseErr

	case "response.completed", "response.incomplete":
		if err := c.resolveCompleted(eventMeta); err != nil {
			return false, err
		}

		return true, nil

	default:
		return false, nil
	}
}

func (c *ClaudeAdapter) ReState() {
	c.HoldData = schemas.HoldStatus{}
	c.CompletedDto = schemas.ResponseCompleted{}
}
