package buildbody

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/geminiconv"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

func validateInput(input []geminiconv.InputItemToGemini) error {
	length := len(input)
	if length == 0 {
		return fmt.Errorf("no input items provided: %s", provider.Gemini)
	}

	finalItem := input[length-1]

	if finalItem.Type != "user_input" &&
		finalItem.Type != "function_result" {
		return fmt.Errorf("illegal invalid input: %s, provider: %s", finalItem.Type, provider.Gemini)
	}

	return nil
}

func buildStatefulInput(input []geminiconv.InputItemToGemini) []geminiconv.InputItemToGemini {
	start := len(input)

	for _, item := range slices.Backward(input) {
		if item.Type != "function_result" {
			break
		}

		start--
	}

	if start == len(input) {
		return input[start-1:]
	}

	return input[start:]
}

// Notes:
// Paid tier: retained for up to 55 days (Google AI Studio typically allows configuring 7, 14, 28, or 55 days) before automatic cleanup.
// Free tier: retained for 1 day only.
// Adjust state_ttl_days dynamically based on your API tier and console retention settings (55 days is only the default for paid tier).
// store defaults to true when omitted; if explicitly set to false, the backend still returns an interaction ID,
// but it is not persisted and cannot be used for stateful continuation.
// Similar behavior applies to stateful OpenAI requests.
func getLastInteractionID(
	newDto geminiconv.GeminiResponse,
	header frontend.HeadersMeta,
	ctx context.Context,
	db *database.DBStore,
	stateTTL *uint64,
) (geminiconv.GeminiResponse, error) {
	if stateTTL == nil {
		return newDto, nil
	}

	interactionTTL := time.Duration(*stateTTL) * 24 * time.Hour

	record, err := db.GetLatestChatRecord(header, ctx)
	if err != nil {
		slog.Error("get latest chat record", "err", err)
		return newDto, err
	}

	if record == nil {
		return newDto, nil
	}

	if record.Provider != provider.Gemini {
		return newDto, nil
	}

	createdAt := time.Unix(record.CreatedAt, 0)

	if record.CreatedAt <= 0 || createdAt.After(time.Now()) {
		slog.Error("invalid chat record CreatedAt", "created_at", record.CreatedAt)
		return newDto, nil
	}

	if time.Since(createdAt) >= interactionTTL {
		slog.Warn("Gemini interaction expired, starting fresh conversation")
		return newDto, nil
	}

	if record.Parameters == nil {
		return newDto, nil
	}

	v1ID, ok := record.Parameters["interaction_id"]
	if !ok {
		return newDto, nil
	}

	interactionID, ok := v1ID.(string)
	if !ok || interactionID == "" {
		slog.Error("invalid interaction_id stored in Gemini Parameters", "interactionID", interactionID)
		return newDto, nil
	}

	newDto.InteractionID = new(interactionID)
	newDto.Input = buildStatefulInput(newDto.Input)
	return newDto, nil
}

func BuildGeminiBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context) (schemas.Request, error) {
	providerConfig := appCtx.Settings.GetProviderConfig(provider.Gemini)
	newDto := geminiconv.NewGeminiResponse()

	//===============================
	//debugutils.PrintReaderJson(body)
	//reader, fn := debugutils.PrintTeeReaderJson(body)
	//===============================

	if err := json.UnmarshalRead(body, &newDto); err != nil {
		slog.Error("Build Gemini body UnmarshalRead error", "err", err)
		return schemas.Request{}, err
	}

	//fn()
	//===============================
	//debugutils.PrintObjectJson(newDto)
	//return schemas.Request{}, nil
	//===============================

	if newDto.Model == "" {
		return schemas.Request{}, fmt.Errorf("body Gemini model is empty")
	}

	if err := infra.VerifyIllegalModel(newDto.Model, appCtx.Settings.GetProviderConfig(provider.Gemini)); err != nil {

		return schemas.Request{}, err
	}

	if err := validateInput(newDto.Input); err != nil {
		return schemas.Request{}, err
	}

	newDto.ResolveFunctionNames()

	newDto.Input = slices.DeleteFunc(newDto.Input, func(item geminiconv.InputItemToGemini) bool {
		return item.IsSkip
	})

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Path:         "v1beta/interactions",
		Provider:     provider.Gemini,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	if webuiCtx.IsTask {
		newDto.Stream = false
		newDto.InteractionID = nil
		requestDto.IsTask = true

	} else {
		// Force streaming when remote tools are present; this is an OpenWebUI frontend constraint rather than a provider or gateway rule.
		if len(newDto.Tools) != 0 {
			newDto.Stream = true
		}

		dto, err := getLastInteractionID(
			newDto, requestDto.WebUIHeaders,
			requestDto.ReqCtx, appCtx.GormDB,
			providerConfig.StateTTLDays,
		)
		if err != nil {
			return schemas.Request{}, err
		}
		newDto = dto

		isStateful := newDto.InteractionID != nil
		mergeToolsResult, err := ResolveGeminiMixedTools(newDto.Input, webuiCtx.ParentID, isStateful)
		if err != nil {
			return schemas.Request{}, err
		}

		newDto.Input = mergeToolsResult

		newDto.Tools, err = infra.BuilderToolsHandler(
			provider.Gemini,
			newDto.Tools,
			appCtx.Settings,
			appCtx.ToolCore,
		)
		if err != nil {
			return schemas.Request{}, err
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
