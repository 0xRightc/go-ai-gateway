package buildbody

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/debugUtils"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
)

func verifyInput(input []map[string]any) error {
	inputLen := len(input)
	if inputLen == 0 {
		return fmt.Errorf("input is empty, 非法请求")
	}

	last := input[inputLen-1]

	if last["role"] != "user" &&
		last["type"] != "function_call_output" {
		return fmt.Errorf("unsupported input ending")
	}

	return nil
}

func StatelessCleaning(input []map[string]any) []map[string]any {
	return slices.DeleteFunc(input, func(item map[string]any) bool {
		return item["type"] == "reasoning"
	})
}

func GetLastRespID(
	input []map[string]any,
	name provider.Name,
	db *database.DBStore,
	ctx context.Context,
	webuiCtx frontend.HeadersMeta,
	stateTTL *uint64,
) ([]map[string]any, string, error) {
	if stateTTL == nil {
		return StatelessCleaning(input), "", nil
	}

	respTTL := time.Duration(*stateTTL) * 24 * time.Hour

	result, err := db.GetLatestChatRecord(webuiCtx, ctx)
	if err != nil {
		slog.Error("GetLatestChatRecord 查询数据库出现错误", "err", err)
		return nil, "", err
	}

	if result == nil {
		return StatelessCleaning(input), "", nil
	}

	if result.Provider != name {
		return StatelessCleaning(input), "", nil
	}

	if time.Now().Unix()-result.CreatedAt >= int64(respTTL.Seconds()) {
		slog.Info("OpenAi resp_id过期,重建执行")
		return StatelessCleaning(input), "", nil
	}

	if result.Parameters == nil {
		return StatelessCleaning(input), "", nil
	}

	respID, ok := result.Parameters["resp_id"]
	if !ok {
		slog.Error("OpenAi 数据库出现空值存储respID")
		return StatelessCleaning(input), "", nil
	}

	respIDStr, ok := respID.(string)
	if !ok || respIDStr == "" || !strings.HasPrefix(respIDStr, "resp_") {
		slog.Error("OpenAi Parameters数据库字段非法存储, resp_id", "resp_id", respID)
		return StatelessCleaning(input), "", nil
	}

	newInput := infra.ExtractIncrementalInput(input)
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
	//debugUtils.PrintReaderJson(body)
	//===============================

	err := json.UnmarshalRead(body, newDto)
	if err != nil {
		slog.Error("Build OpenaiBody Unmarshal failed", "error", err)
		return schemas.Request{}, fmt.Errorf("request body 读取失败: %w", err)
	}
	//===============================
	debugUtils.PrintObjectJson(newDto)
	//return schemas.Request{}, nil
	//===============================

	if newDto.Model == "" {
		return schemas.Request{}, fmt.Errorf("model is empty, model非法输入")
	}

	if err = infra.VerifyIllegalModel(newDto.Model, providerConfig); err != nil {
		return schemas.Request{}, err
	}

	newDto.Tools = infra.RemoteFilter(appCtx.Settings.AllowTools(), newDto.Tools)

	requestDto := schemas.Request{
		Method:       http.MethodPost,
		Path:         "/v1/responses",
		Provider:     provider.Openai,
		ReqCtx:       ctx,
		WebUIHeaders: webuiCtx,
	}

	newDto.RespID = nil

	/*	Utility Task 为一次性独立请求，不继承主会话 Response State。
		OpenAI 不接受 context_management=[]；compact_threshold=None 实测可正常请求，
		但官方未定义 None 的具体语义。此类短请求即使采用默认 Compaction 阈值，
		也不会影响 Gateway 的主 Conversation State。*/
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

		// 仅对正常聊天中的 OpenWebUI 远程 Tool 强制流式
		if len(newDto.Tools) > 0 {
			newDto.Stream = true
		}

		localTool, err := appCtx.ToolCore.GetLocalTool(provider.Openai)
		if err != nil {
			return schemas.Request{}, err
		}

		newDto.Tools = slices.Concat(newDto.Tools, localTool)
	}

	requestDto.Stream = newDto.Stream

	bodyBytes, err := json.Marshal(newDto)
	if err != nil {
		return schemas.Request{}, err
	}

	requestDto.Body = bodyBytes
	return requestDto, nil

}
