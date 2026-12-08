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
	"go-ai-gateway/internal/services/geminiConverter"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"
)

func validateInput(input []geminiConverter.InputItemToGemini) error {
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

func buildStatefulInput(input []geminiConverter.InputItemToGemini) []geminiConverter.InputItemToGemini {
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

// 注意:
// Paid Tier（付费层级）：最长保留 55 天（在 Google AI Studio 中通常支持配置 7、14、28 或 55 天），到期后会自动清理。
// Free Tier（免费层级）：只保留 1 天
// 结合自身API 情况进行动态调整，55天不是标准固定,是属于付费层级的默认天数,若在控制台修改了时间,需进行相对应的更改
// store: true 该键在不传的情况下默认为true,若显式设置为False,model后端依然会返回interactionID,但不再具有持久性,无法状态续接
// openAI 有状态相似
func getLastInteractionID(
	newDto geminiConverter.GeminiResponse,
	header frontend.HeadersMeta,
	ctx context.Context,
	db *database.DBStore,
	stateTTL *uint64,
) (geminiConverter.GeminiResponse, error) {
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
		slog.Warn("Gemini interaction过期,重建执行")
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
		slog.Error("Gemini Parameters数据库字段非法存储, interactionID", "interactionID", interactionID)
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
	newDto := geminiConverter.NewGeminiResponse()

	//===============================
	//debugUtils.PrintReaderJson(body)
	//reader, fn := debugUtils.PrintTeeReaderJson(body)
	//===============================

	if err := json.UnmarshalRead(body, &newDto); err != nil {
		slog.Error("Build Gemini body UnmarshalRead error", "err", err)
		return schemas.Request{}, err
	}

	//fn()
	//===============================
	//debugUtils.PrintObjectJson(newDto)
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

	newDto.Input = slices.DeleteFunc(newDto.Input, func(item geminiConverter.InputItemToGemini) bool {
		return item.IsSkip
	})

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Stream:       newDto.Stream,
		Path:         "v1beta/interactions",
		Provider:     provider.Gemini,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	if webuiCtx.IsTask {
		newDto.Stream = false
		newDto.InteractionID = nil

	} else {
		// Remote TOOL非空下,强制走流式,该规则非provider/gateway规则,为前端openWebui的自身限制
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
