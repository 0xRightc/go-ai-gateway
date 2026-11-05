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

func (cf *ChatFlow) chatFlowStep() iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {

	}
}

func (cf *ChatFlow) Run() (FlowResponse, error) {
	resultResp := FlowResponse{
		ContentType: "application/json",
	}

	if cf.dto.WebUIHeaders.IsTask != "" {
		if cf.dto.Stream {
			return FlowResponse{}, fmt.Errorf("utility Task任务流式穿透,网关业务逻辑代码错误")
		}

		count := 0

		for dataByte, err := range cf.runner(cf.appCtx, cf.dto) {
			if err != nil {
				return FlowResponse{}, err
			}

			count++
			if count > 1 {
				return FlowResponse{}, fmt.Errorf("非流式 Runner 返回了多个响应")
			}

			resultResp.Body = io.NopCloser(bytes.NewReader(dataByte))
		}

		if count == 0 {
			return FlowResponse{}, fmt.Errorf("非流式 Runner 未返回响应")
		}

		return resultResp, nil
	}

	if cf.dto.Stream {
		resultResp.ContentType = "text/event-stream"
	}

	reader, writer := io.Pipe()
	go func() {
		defer func() {
			_ = writer.Close()
		}()

		for data, err := range cf.chatFlowStep() {
			if err != nil {
				_ = writer.CloseWithError(err)
				return
			}

			if _, err := writer.Write(data); err != nil {
				return
			}

		}

	}()

	resultResp.Body = reader
	return resultResp, nil
}
