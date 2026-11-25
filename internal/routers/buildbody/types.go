package buildbody

import (
	"context"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/schemas"
	"io"
)

type BodyBuilder func(
	*appcontext.AppCtx,
	io.ReadCloser,
	frontend.HeadersMeta,
	context.Context,
) (schemas.Request, error)
