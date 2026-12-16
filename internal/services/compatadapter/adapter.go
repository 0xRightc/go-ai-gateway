package compatadapter

import (
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"slices"
)

type CompatAdapter struct {
	dto    schemas.Request
	appCtx *appcontext.AppCtx

	CompletedDto schemas.ResponseCompleted
	HoldData     schemas.HoldStatus

	// pendingCalls stores function call IDs awaiting client outputs
	// for incremental input construction in stateful conversations.
	pendingCalls sse.PendingCallIDs
}

func NewAdapter(dto schemas.Request, appCtx *appcontext.AppCtx) (*CompatAdapter, error) {
	return &CompatAdapter{dto: dto, appCtx: appCtx}, nil
}

func (c *CompatAdapter) GetHoldStatus() schemas.HoldStatus {
	return c.HoldData
}

func (c *CompatAdapter) GetNextFuncReq() (schemas.Request, error) {
	return schemas.Request{}, fmt.Errorf(
		"compat_provider: internal tool orchestration is not supported",
	)
}

func (c *CompatAdapter) parseCompleted(eventMeta sse.EventMetaData) error {
	baseCompleted, err := sse.ParseSSEEvent[schemas.ResponseCompleted](eventMeta.Data)
	if err != nil {
		return fmt.Errorf("provider: %q parse completion event failed: %w", c.dto.Provider, err)
	}

	c.CompletedDto = baseCompleted

	c.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: eventMeta.Raw,
	}
	return nil
}

func (c *CompatAdapter) NormalizeResponse(line []byte) error {
	// Non-streaming mode does not handle complex task orchestration.
	var baseResponse schemas.ResponseCompleted

	if err := json.Unmarshal(line, &baseResponse.Response); err != nil {
		return err
	}

	if slices.ContainsFunc(baseResponse.Response.Output, func(item schemas.OpenaiOutputItem) bool {
		return item.Type == "function_call"
	}) {
		return fmt.Errorf("compat provider non-streaming mode does not support tool execution; please switch modes and retry")
	}

	c.CompletedDto = baseResponse

	c.HoldData = schemas.HoldStatus{
		Mode:          schemas.HoldNone,
		CompletedData: line,
	}

	return nil
}

func (c *CompatAdapter) GetPersistData() dbtables.PersistData {
	var parameters map[string]any

	if c.dto.Provider.SupportsStateful() &&
		c.CompletedDto.Response.RespID != "" {
		parameters = map[string]any{
			"resp_id": c.CompletedDto.Response.RespID,
		}

		if len(c.pendingCalls) > 0 {
			parameters["pending_call_ids"] = c.pendingCalls
		}
	}

	return dbtables.BuilderPersistData(
		c.dto.WebUIHeaders,
		c.dto.Provider,
		c.CompletedDto,
		parameters,
	)
}

func (c *CompatAdapter) InterceptEvent(event []byte) (bool, error) {
	if c.HoldData.Mode != schemas.HoldPending {
		return true, nil
	}

	eventMeta, err := sse.DeconstructEvent(event)
	if err != nil {
		return false, err
	}

	switch eventMeta.Route {
	case "error":
		sseErr, err := sse.ParseSSEEvent[CompatError](eventMeta.Data)
		if err != nil {
			return false, err
		}
		return false, fmt.Errorf(
			"provider: %q: %s",
			c.dto.Provider,
			sseErr.Error(),
		)

	case "response.failed":
		ErrDto, err := sse.ParseSSEEvent[CompatFailedError](eventMeta.Data)
		if err != nil {
			return false, err
		}
		return false, fmt.Errorf(
			"provider: %q: %s",
			c.dto.Provider,
			ErrDto.Error(),
		)

	case "response.output_item.done":
		if !c.dto.Provider.SupportsStateful() {
			return false, nil
		}

		return sse.HandleOutputItemDone(
			eventMeta,
			&c.pendingCalls,
			nil,
		)

	case "response.completed":
		err := c.parseCompleted(eventMeta)
		if err != nil {
			return false, err
		}
		return true, nil

	default:
		return false, nil

	}
}

func (c *CompatAdapter) ReState() {
	c.HoldData = schemas.HoldStatus{}
	c.CompletedDto = schemas.ResponseCompleted{}
	c.pendingCalls = nil
}
