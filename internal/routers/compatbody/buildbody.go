package compatbody

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

func validateInput(schema *CompatRequestDto) error {
	if len(schema.Input) == 0 {
		return fmt.Errorf("input is empty")
	}

	if schema.Model == "" {
		return fmt.Errorf("model is empty")
	}

	return nil

}

func statelessSafeCleaning(input []map[string]jsontext.Value) []map[string]jsontext.Value {
	return slices.DeleteFunc(input, func(item map[string]jsontext.Value) bool {
		itemType, err := jsontext.AppendUnquote(nil, item["type"])
		if err != nil {
			return false
		}
		return string(itemType) == "reasoning"
	})
}

func statefulInput(input []map[string]jsontext.Value) []map[string]jsontext.Value {
	start := len(input)
	for _, item := range slices.Backward(input) {
		itemType, err := jsontext.AppendUnquote(nil, item["type"])

		if err != nil || string(itemType) != "function_call_output" {
			break
		}

		start--
	}

	if start == len(input) {
		return input[start-1:]
	}

	return input[start:]
}

func getLastRespId(
	input []map[string]jsontext.Value,
	name provider.Name,
	db *database.DBStore,
	providerConfig configstore.ProviderConfig,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context,
) (*string, []map[string]jsontext.Value) {

	if providerConfig.StateTTLDays == nil {
		return nil, statelessSafeCleaning(input)
	}

	result, err := db.GetLatestChatRecord(webuiCtx, ctx)
	if err != nil {
		slog.Error("GetLatestChatRecord database query failed", "err", err)
		return nil, statelessSafeCleaning(input)
	}

	if result == nil || result.Parameters == nil {
		return nil, statelessSafeCleaning(input)
	}

	if result.Provider != name {
		return nil, statelessSafeCleaning(input)
	}

	interactionTTL := time.Duration(*providerConfig.StateTTLDays) * 24 * time.Hour
	createdAt := time.Unix(result.CreatedAt, 0)

	if result.CreatedAt <= 0 || createdAt.After(time.Now()) {
		slog.Error("invalid chat record CreatedAt", "created_at", result.CreatedAt)
		return nil, statelessSafeCleaning(input)
	}

	if time.Since(createdAt) >= interactionTTL {
		return nil, statelessSafeCleaning(input)
	}

	respID, ok := result.Parameters["resp_id"].(string)
	if !ok || respID == "" {
		return nil, statelessSafeCleaning(input)
	}

	return new(respID), statefulInput(input)

}

func BuildBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context) (schemas.Request, error) {

	providerName := ctx.Value(ProviderNameKey).(provider.Name)
	providerConfig := appCtx.Settings.GetProviderConfig(providerName)

	integralSchema, err := NewCompatRequestDto(providerName, body)
	if err != nil {
		return schemas.Request{}, err
	}

	baseSchema := integralSchema.GetBase()

	if err = validateInput(baseSchema); err != nil {
		return schemas.Request{}, fmt.Errorf("provider: %q, %w", providerName, err)
	}

	if err = infra.VerifyIllegalModel(baseSchema.Model, providerConfig); err != nil {
		return schemas.Request{}, fmt.Errorf("provider: %q, %w", providerName, err)
	}

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Path:         "/v1/responses",
		Provider:     providerName,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	if webuiCtx.IsTask {
		baseSchema.Stream = false
		requestDto.IsTask = true
	} else {
		if len(baseSchema.Tools) > 0 {
			baseSchema.Stream = true
		}

		newTools, err := infra.BuilderToolsHandler(
			providerName,
			baseSchema.Tools,
			appCtx.Settings,
			appCtx.ToolCore,
		)
		if err != nil {
			return schemas.Request{}, err
		}
		baseSchema.Tools = newTools

		if providerName.SupportsStateful() {
			integralSchema, ok := integralSchema.(StatefulCompatRequest)
			if !ok {
				return schemas.Request{}, fmt.Errorf(
					"stateful provider does not implement StatefulCompatRequest: %q",
					providerName,
				)

			}

			respID, newInput := getLastRespId(
				baseSchema.Input,
				providerName,
				appCtx.GormDB,
				providerConfig,
				webuiCtx,
				ctx,
			)

			integralSchema.SetStateful(respID, newInput)
		}

		if configure, ok := integralSchema.(RequestConfigurer); ok {
			configure.Configure(webuiCtx)
		}
	}

	bodyBytes, err := integralSchema.EncoderBody()
	if err != nil {
		return schemas.Request{}, err
	}

	requestDto.Body = bodyBytes
	requestDto.Stream = baseSchema.Stream

	return requestDto, nil
}
