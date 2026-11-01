package buildbody

import (
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/infra"
	"go-ai-gateway/internal/schemas"
	"io"
	"log/slog"
)

func BuildOpenaiBody(appCtx *appcontext.AppCtx, body io.ReadCloser) (schemas.OpenAIRespDTO, error) {
	newDto := schemas.NewOpenAIReqDTO()

	err := json.UnmarshalRead(body, newDto)
	if err != nil {
		slog.Error("Build OpenaiBody Unmarshal err:", err)
		return schemas.OpenAIRespDTO{}, fmt.Errorf("request body 读取失败: \n%w", err)
	}

	newDto.Tools = infra.RemoteFilter(appCtx.Settings.RemoteTools, newDto.Tools)

	return schemas.OpenAIRespDTO{}, nil

}
