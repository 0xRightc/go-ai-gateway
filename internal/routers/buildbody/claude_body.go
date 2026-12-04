package buildbody

import (
	"context"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/debugUtils"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/schemas"
	"io"
)

func BuildClaudeBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context) (schemas.Request, error) {

	//===============================
	debugUtils.PrintReaderJson(body)
	//===============================

	return schemas.Request{}, nil
}
