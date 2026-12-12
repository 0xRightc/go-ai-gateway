package buildbody

import (
	"context"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/debugUtils"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/claudeconv"
	"io"
	"net/http"
)

func validateMessage(message []claudeconv.InputItemToClaude) error {
	if len(message) == 0 {
		return fmt.Errorf("no input items provided: %s", provider.Claude)
	}
	return nil
}

var _ BodyBuilder = BuildClaudeBody

func BuildClaudeBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context) (schemas.Request, error) {

	//===============================
	//debugUtils.PrintReaderJson(body)
	//reader, fn := debugUtils.PrintTeeReaderJson(body)
	//readerCloser := io.NopCloser(reader)
	//===============================

	newDto, err := claudeconv.NewClaudeRequestDto(
		body, appCtx.Settings.GetProviderConfig(provider.Claude))
	if err != nil {
		return schemas.Request{}, err
	}
	//fn()
	//===============================
	debugUtils.PrintObjectJson(newDto)
	//===============================

	if newDto.Model == "" {
		return schemas.Request{}, fmt.Errorf("the Claude model is required")
	}

	if err := infra.VerifyIllegalModel(
		newDto.Model,
		appCtx.Settings.GetProviderConfig(provider.Claude),
	); err != nil {

		return schemas.Request{}, err
	}

	if err := validateMessage(newDto.Messages); err != nil {
		return schemas.Request{}, err
	}

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Path:         "v1/messages",
		Provider:     provider.Claude,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	if webuiCtx.IsTask {
		newDto.Stream = false
		newDto.CacheControl = claudeconv.CacheConfig{}
		newDto.OutputConfig = claudeconv.ClaudeOutputConfig{}
		newDto.ThinkingConfig = claudeconv.ThinkingConfig{}
	} else {
		newDto.Tools, err = infra.BuilderToolsHandler(
			provider.Claude,
			newDto.Tools,
			appCtx.Settings,
			appCtx.ToolCore,
		)

		if err != nil {
			return schemas.Request{}, err
		}

		if len(newDto.Tools) > 0 {
			newDto.Stream = true
		}

	}

	requestDto.Stream = newDto.Stream
	bodyBytes, err := infra.MarshalOrderlyBody(newDto)
	if err != nil {
		return schemas.Request{}, err
	}

	requestDto.Body = bodyBytes

	return requestDto, nil
}
