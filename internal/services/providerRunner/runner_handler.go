package providerRunner

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/geminiConverter"
	"go-ai-gateway/internal/services/sse"
	"io"
	"iter"
)

type ResponseTransform func(io.ReadCloser, bool) (io.ReadCloser, error)

// RunnerFunc1 转换响应读取接口。
// 原始 body 由 RunnerHandler 负责关闭。
// 返回的 reader 由 RunnerHandler 单独关闭；
// 其 Close 不得再次关闭原始 body。

var TransformMapping = map[provider.Name]ResponseTransform{
	provider.Gemini: GeminiTransform,
	provider.Openai: OpenaiTransform,
}

func EventRead(buf *bufio.Reader) ([]byte, error) {
	event := make([]byte, 0)

	for {
		line, err := buf.ReadBytes('\n')
		event = append(event, line...)
		if err != nil {
			return event, err
		}

		if bytes.Equal(line, []byte("\n")) || bytes.Equal(line, []byte("\r\n")) {
			return event, nil
		}
	}
}

func RunnerHandler(transform ResponseTransform, appCtx *appcontext.AppCtx, dto schemas.Request) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		resp, err := appCtx.Client.DoRun(dto)
		if err != nil {
			yield(nil, err)
			return
		}

		defer func() {
			_ = resp.Body.Close()
		}()

		reader, err := transform(resp.Body, dto.Stream)
		if err != nil {
			yield(nil, err)
			return
		}

		defer func() {
			_ = reader.Close()
		}()

		if !dto.Stream {
			dataBytes, err := io.ReadAll(reader)
			if err != nil {
				yield(nil, err)
				return
			}
			yield(dataBytes, nil)
			return

		}
		buf := bufio.NewReader(reader)

		for {
			if dto.ReqCtx.Err() != nil {
				return
			}
			event, err := EventRead(buf)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					yield(nil, err)
					return
				}
			}

			if len(event) == 0 {
				return
			}

			if !bytes.HasSuffix(event, []byte("\n\n")) &&
				!bytes.HasSuffix(event, []byte("\n\r\n")) {
				yield(nil, fmt.Errorf("invalid SSE event boundary: len=%d, raw=%q, readErr=%v",
					len(event), event, err))
				return
			}

			if !yield(event, nil) {
				return
			}
		}

	}
}

func GeminiTransform(body io.ReadCloser, isStream bool) (io.ReadCloser, error) {
	if !isStream {
		dataBytes, err := geminiConverter.NonStreamMW(body)
		if err != nil {
			return nil, err
		}
		return io.NopCloser(bytes.NewReader(dataBytes)), nil
	}

	handle := geminiConverter.NewGeminiMiddleware()
	reader := sse.StreamMW(body, handle)
	return reader, nil
}

func OpenaiTransform(body io.ReadCloser, stream bool) (io.ReadCloser, error) {
	_ = stream
	return io.NopCloser(body), nil
}
