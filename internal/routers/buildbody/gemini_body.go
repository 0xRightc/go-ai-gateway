package buildbody

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"log/slog"
)

func BuildGeminiBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx schemas.WebUIHeaders,
	ctx context.Context) (schemas.Request, error) {

	newDto := NewGeminiResponse()

	if err := json.UnmarshalRead(body, &newDto); err != nil {
		slog.Error("Build Gemini body UnmarshalRead error: ", err)
		return schemas.Request{}, err
	}

	if newDto.Model == "" {
		return schemas.Request{}, fmt.Errorf("body Gemini model is empty")
	}

	if err := infra.VerifyIllegalModel(newDto.Model, provider.Gemini, appCtx.Settings.FilterRoles); err != nil {
		return schemas.Request{}, err
	}

	return schemas.Request{}, nil

}
