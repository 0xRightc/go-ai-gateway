package buildbody

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/conversation"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

func verifyInput(input []map[string]jsontext.Value) (err error) {
	inputLen := len(input)
	if inputLen == 0 {
		return fmt.Errorf("input is empty: invalid request")
	}

	last := input[inputLen-1]

	role, err := jsontext.AppendUnquote(nil, last["role"])
	itemType, err := jsontext.AppendUnquote(nil, last["type"])

	if err != nil {
		return fmt.Errorf("input is invalid: invalid request %w", err)
	}

	if string(role) != "user" &&
		string(itemType) != "function_call_output" {
		return fmt.Errorf("unsupported input ending")
	}

	return nil
}

func StatelessCleaning(input []map[string]jsontext.Value) []map[string]jsontext.Value {
	return slices.DeleteFunc(input, func(item map[string]jsontext.Value) bool {
		role, err := jsontext.AppendUnquote(nil, item["type"])
		if err != nil {
			slog.Error("stateless cleaning: invalid request", "error", err)
			return false
		}

		return string(role) == "reasoning"
	})
}

func GetLastRespID(
	input []map[string]jsontext.Value,
	name provider.Name,
	db *database.DBStore,
	ctx context.Context,
	webuiCtx frontend.HeadersMeta,
	stateTTL *uint64,
) ([]map[string]jsontext.Value, string, error) {
	if stateTTL == nil {
		return StatelessCleaning(input), "", nil
	}

	respTTL := time.Duration(*stateTTL) * 24 * time.Hour

	result, err := db.GetLatestChatRecord(webuiCtx, ctx)
	if err != nil {
		slog.Error("GetLatestChatRecord database query failed", "err", err)
		return nil, "", err
	}

	if result == nil {
		return StatelessCleaning(input), "", nil
	}

	if result.Provider != name {
		return StatelessCleaning(input), "", nil
	}

	if time.Now().Unix()-result.CreatedAt >= int64(respTTL.Seconds()) {
		slog.Info("OpenAI resp_id expired, starting fresh conversation")
		return StatelessCleaning(input), "", nil
	}

	if result.Parameters == nil {
		return StatelessCleaning(input), "", nil
	}

	respID, ok := result.Parameters["resp_id"]
	if !ok {
		slog.Error("OpenAI chat record missing resp_id in database")
		return StatelessCleaning(input), "", nil
	}

	respIDStr, ok := respID.(string)
	if !ok || respIDStr == "" || !strings.HasPrefix(respIDStr, "resp_") {
		slog.Error("invalid resp_id stored in OpenAI Parameters", "resp_id", respID)
		return StatelessCleaning(input), "", nil
	}

	pendingCallIDs, _ := result.Parameters["pending_call_ids"].([]any)
	newInput, err := conversation.ExtractIncrementalInput(input, pendingCallIDs, conversation.ResolveOpenaiItem)
	if err != nil {
		return nil, "", err
	}
	return newInput, respIDStr, nil

}

func BuildOpenaiBody(
	appCtx *appcontext.AppCtx,
	body io.ReadCloser,
	webuiCtx frontend.HeadersMeta,
	ctx context.Context) (schemas.Request, error) {
	providerConfig := appCtx.Settings.GetProviderConfig(provider.Openai)
	newDto := schemas.NewOpenAIReqDTO()

	//===============================
	//debugutils.PrintReaderJson(body)
	//reader, fn := debugutils.PrintTeeReaderJson(body)
	//===============================

	err := json.UnmarshalRead(body, newDto)
	if err != nil {
		slog.Error("Build OpenaiBody Unmarshal failed", "error", err)
		return schemas.Request{}, fmt.Errorf("failed to read request body: %w", err)
	}

	//fn()
	//===============================
	//debugutils.PrintObjectJson(newDto)
	//return schemas.Request{}, nil
	//===============================

	if newDto.Model == "" {
		return schemas.Request{}, fmt.Errorf("model is empty: invalid model input")
	}

	if err = infra.VerifyIllegalModel(newDto.Model, providerConfig); err != nil {
		return schemas.Request{}, err
	}

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Path:         "/v1/responses",
		Provider:     provider.Openai,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	newDto.RespID = nil

	/*	Utility tasks are one-off standalone requests and do not inherit the main conversation response state.
		OpenAI does not accept context_management=[]; compact_threshold=null works in practice,
		though its exact semantics are undocumented. Using the default compaction threshold for these
		short utility requests does not affect the gateway's main conversation state. */
	if webuiCtx.IsTask {
		newDto.Stream = false
		requestDto.IsTask = true
	} else {
		if err = verifyInput(newDto.Input); err != nil {
			return schemas.Request{}, err
		}

		newInput, respID, err := GetLastRespID(
			newDto.Input,
			provider.Openai,
			appCtx.GormDB,
			ctx,
			webuiCtx,
			providerConfig.StateTTLDays,
		)
		if err != nil {
			return schemas.Request{}, err
		}

		hasRespID := respID != ""
		if hasRespID {
			newDto.RespID = new(respID)
		}

		mergeToolInput, err := ResolveOpenaiMixedTools(newInput, webuiCtx.ParentID, hasRespID)
		if err != nil {
			return schemas.Request{}, err
		}
		newDto.Input = mergeToolInput

		// Force streaming only when OpenWebUI remote tools are present in normal chat requests.
		if len(newDto.Tools) > 0 {
			newDto.Stream = true
		}

		newDto.Tools, err = infra.BuilderToolsHandler(
			provider.Openai,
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
