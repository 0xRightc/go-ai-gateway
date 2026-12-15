package chatflow

import (
	"bytes"
	"context"
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services"
	"go-ai-gateway/internal/services/providerRunner"
	"io"
	"iter"
	"log/slog"
	"runtime/debug"
)

type chatFlowStep uint64

const (
	initStep chatFlowStep = iota
	streamStep
	nonStreamStep
	PersistDataStep
	beginLocalFuncStep
	pushCompletedStep
	finishStep
)

type FlowResponse struct {
	Body        io.ReadCloser
	ContentType string
}

type ChatFlow struct {
	appCtx    *appcontext.AppCtx
	client    *apiclient.APIClient
	ctx       context.Context
	dto       schemas.Request
	transform providerRunner.ResponseTransform
	adapter   services.Adapter

	stepDone bool
	flowStep chatFlowStep
}

func NewChatFlow(appCtx *appcontext.AppCtx, ctx context.Context, dto schemas.Request) (*ChatFlow, error) {
	cf := &ChatFlow{
		appCtx:   appCtx,
		client:   appCtx.Client,
		ctx:      ctx,
		dto:      dto,
		flowStep: initStep,
	}

	transForm, ok := providerRunner.TransformMapping[dto.Provider]
	if !ok {
		return nil, fmt.Errorf("providerRunner lookup failed, unknown provider: %s", dto.Provider)
	}

	cf.transform = transForm

	adapter, ok := services.AdapterMapping[dto.Provider]
	if !ok {
		return nil, fmt.Errorf("provider adapter lookup failed, unknown provider: %s", dto.Provider)
	}

	result, err := adapter(dto, appCtx)
	if err != nil {
		return nil, err
	}

	cf.adapter = result

	return cf, nil
}

func (cf *ChatFlow) chatFlowStep(resp iter.Seq2[[]byte, error]) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {

		var next func() ([]byte, error, bool)
		var stop func()

		defer func() {
			if stop != nil {
				stop()
			}
		}()

		for !cf.stepDone {

			switch cf.flowStep {
			case initStep:
				next, stop = iter.Pull2(resp)
				if cf.dto.Stream {
					cf.flowStep = streamStep
					continue
				}

				cf.flowStep = nonStreamStep

			case streamStep:
				line, err, ok := next()
				if err != nil {
					yield(nil, err)
					return
				}

				if !ok {
					holdStatus := cf.adapter.GetHoldStatus()
					switch holdStatus.Mode {
					case schemas.HoldPending:
						err := fmt.Errorf("%s: SSE stream ended without a resolved HoldStatus", cf.dto.Provider)
						slog.Error(err.Error())
						yield(nil, err)
						return

					default:
						cf.flowStep = PersistDataStep
						continue

					}
				}

				isSwallow, err := cf.adapter.InterceptEvent(line)
				if err != nil {
					yield(nil, err)
					return
				}

				if isSwallow {
					continue
				}

				if !yield(line, nil) {
					return
				}

			case nonStreamStep:
				// Non-streaming is a lightweight path for basic text responses and debugging; it does not handle complex tasks or tool execution.
				var data []byte
				count := 0

			loopBreak:
				for {
					snapDate, err, ok := next()
					if err != nil {
						yield(nil, err)
						return
					}

					switch {
					case count == 1 && !ok:
						if err = cf.adapter.NormalizeResponse(data); err != nil {
							yield(nil, err)
							return
						}
						cf.flowStep = PersistDataStep

						break loopBreak

					case count == 0 && !ok:
						yield(data, fmt.Errorf(
							"provider: %s non-stream response: expected one item, got none",
							cf.dto.Provider,
						))
						return

					case count == 1 && ok:
						yield(data, fmt.Errorf(
							"provider: %s non-stream response: expected exactly one item, got multiple",
							cf.dto.Provider,
						))
						return

					default:
						data = snapDate
						count++
					}

				}

			case beginLocalFuncStep:
				switch cf.adapter.GetHoldStatus().Mode {
				case schemas.HoldDrop:
					nextReq, err := cf.adapter.GetNextFuncReq()
					if err != nil {
						yield(nil, err)
						return
					}

					stop()
					cf.adapter.ReState()

					cf.dto = nextReq

					resp = providerRunner.RunnerHandler(cf.transform, cf.appCtx, nextReq)
					cf.flowStep = initStep

				case schemas.HoldCache:
					if _, err := cf.adapter.GetNextFuncReq(); err != nil {
						yield(nil, err)
						return
					}

					cf.flowStep = pushCompletedStep

				default:
					yield(nil, fmt.Errorf("provider:%s beginLocalFuncStep unexpected  hold", cf.dto.Provider))
					return
				}

			case PersistDataStep:
				cf.SavePersistData()

				switch mode := cf.adapter.GetHoldStatus().Mode; mode {
				case schemas.HoldPending:
					yield(nil, fmt.Errorf("provider:%s PersistDataStep unexpected pending hold", cf.dto.Provider))
					return

				case schemas.HoldNone:
					cf.flowStep = pushCompletedStep

				default:
					cf.flowStep = beginLocalFuncStep
				}

			case pushCompletedStep:
				completedDto := cf.adapter.GetHoldStatus()
				if !yield(completedDto.CompletedData, nil) {
					return
				}
				cf.flowStep = finishStep

			case finishStep:
				cf.stepDone = true
				cf.adapter.ReState()
			}
		}
	}
}

func (cf *ChatFlow) Run() (FlowResponse, error) {
	resultResp := FlowResponse{
		ContentType: "application/json",
	}

	resp := providerRunner.RunnerHandler(cf.transform, cf.appCtx, cf.dto)

	if cf.dto.IsTask && cf.dto.Stream {
		slog.Error("utility task unexpectedly reached streaming path: gateway logic error", "provider", cf.dto.Provider)
		return FlowResponse{}, fmt.Errorf("utility task unexpectedly reached streaming path: gateway logic error")
	}

	if !cf.dto.IsTask {
		resp = cf.chatFlowStep(resp)
	}

	if !cf.dto.Stream {
		count := 0
		var nonStreamData []byte
		for nonStream, err := range resp {
			if err != nil {
				return FlowResponse{}, err
			}

			count++
			if count > 1 {
				slog.Error("non-stream runner returned multiple responses", "provider", cf.dto.Provider)
				return FlowResponse{}, fmt.Errorf("non-stream runner returned multiple responses")
			}

			nonStreamData = nonStream
		}

		if count == 0 {
			slog.Error("non-stream runner returned no response", "provider", cf.dto.Provider)
			return FlowResponse{}, fmt.Errorf("non-stream runner returned no response")
		}

		resultResp.Body = io.NopCloser(bytes.NewReader(nonStreamData))
		return resultResp, nil
	}

	reader, writer := io.Pipe()
	resultResp.ContentType = "text/event-stream"

	go func() {
		defer func() {
			if p := recover(); p != nil {
				err := fmt.Errorf("SSE writer panic: %v", p)

				slog.Error("SSE writer panic",
					"error", err,
					"stack", string(debug.Stack()),
				)

				_ = writer.CloseWithError(err)
				return
			}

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
