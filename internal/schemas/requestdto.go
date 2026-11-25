package schemas

import (
	"context"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/provider"
)

type Request struct {
	Method   string
	Stream   bool
	Path     string
	Provider provider.Name

	ReqCtx       context.Context
	WebUIHeaders frontend.HeadersMeta
	IsTask       bool

	Body []byte
}
