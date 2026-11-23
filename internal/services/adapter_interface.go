package services

import (
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database/dbtables"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/geminiAdapter"
	"go-ai-gateway/internal/services/openaiAdapter"
)

type Adapter interface {
	ReState()
	InterceptEvent([]byte) (bool, error)
	GetHoldStatus() schemas.HoldStatus
	GetPersistData() dbtables.PersistData
	GetNextFuncReq() (schemas.Request, error)
	NormalizeResponse(line []byte) error
}

type AdapterFactory func(schemas.Request, *appcontext.AppCtx) (Adapter, error)

func WrapFactory[T Adapter](factory func(schemas.Request, *appcontext.AppCtx) (T, error)) AdapterFactory {
	return func(dto schemas.Request, appCtx *appcontext.AppCtx) (Adapter, error) {
		return factory(dto, appCtx)
	}
}

var AdapterMapping = map[provider.Name]AdapterFactory{
	provider.Openai: WrapFactory(openaiAdapter.NewAdapter),
	provider.Gemini: WrapFactory(geminiAdapter.NewAdapter),
}
