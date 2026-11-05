package chatflow

import (
	"bytes"
	"context"
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/providerRunner"
	"io"
	"iter"
	"log/slog"
)

type FlowResponse struct {
	Body        io.ReadCloser
	ContentType string
	StatusCode  int
}

type ChatFlow struct {
	appCtx *appcontext.AppCtx
	client *apiclient.APIClient
	ctx    context.Context
	dto    schemas.Request
	runner providerRunner.RunnerFunc
}

func NewChatFlow(appCtx *appcontext.AppCtx, ctx context.Context, dto schemas.Request) (*ChatFlow, error) {
	cf := &ChatFlow{
		appCtx: appCtx,
		client: appCtx.Client,
		ctx:    ctx,
		dto:    dto,
	}

	runner, ok := providerRunner.RunnerMapping[dto.Provider]
	if !ok {
		return &ChatFlow{}, fmt.Errorf("providerRunner 发生穿透, 未知provider: %s", dto.Provider)
	}

	cf.runner = runner

	return cf, nil
}

func (cf *ChatFlow) chatFlowStep(resp iter.Seq2[[]byte, error]) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {

	}
}

func (cf *ChatFlow) Run() (FlowResponse, error) {
	resultResp := FlowResponse{
		ContentType: "application/json",
	}

	resp := cf.runner(cf.appCtx, cf.dto)

	if cf.dto.IsTask && cf.dto.Stream {
		slog.Error("utility Task任务流式穿透,网关业务逻辑代码错误", "provider", cf.dto.Provider)
		return FlowResponse{}, fmt.Errorf("utility Task任务流式穿透,网关业务逻辑代码错误")
	}

	if !cf.dto.IsTask {
		resp = cf.chatFlowStep(resp)
	}

	if !cf.dto.Stream {
		count := 0
		var nonSteamData []byte
		for nonSteam, err := range resp {
			if err != nil {
				return FlowResponse{}, err
			}

			count++
			if count > 1 {
				slog.Error("非流式 Runner 返回了多个响应", "provider", cf.dto.Provider)
				return FlowResponse{}, fmt.Errorf("非流式 Runner 返回了多个响应")
			}

			nonSteamData = nonSteam
		}

		if count == 0 {
			slog.Error("非流式 Runner 未返回响应", "provider", cf.dto.Provider)
			return FlowResponse{}, fmt.Errorf("非流式 Runner 未返回响应")
		}

		resultResp.Body = io.NopCloser(bytes.NewReader(nonSteamData))
		return resultResp, nil
	}

	reader, writer := io.Pipe()
	resultResp.ContentType = "text/event-stream"

	go func() {
		defer func() {
			_ = writer.Close()
		}()
		for streamLine, err := range resp {
			if err != nil {
				_ = writer.CloseWithError(err)
				return
			}

			if _, err := writer.Write(streamLine); err != nil {
				_ = writer.CloseWithError(err)
				return
			}

		}
	}()

	resultResp.Body = reader
	return resultResp, nil
}
