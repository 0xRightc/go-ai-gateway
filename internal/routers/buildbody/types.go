package buildbody

import (
	"context"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/schemas"
	"io"
)

type BodyBuilder func(
	*appcontext.AppCtx,
	io.ReadCloser,
	schemas.WebUIHeaders,
	context.Context,
) (schemas.Request, error)
