package providerRunner

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/claudeconv"
	"go-ai-gateway/internal/services/geminiconv"
	"go-ai-gateway/internal/services/sse"
	"io"
	"iter"
)

type ResponseTransform func(io.ReadCloser, bool) (io.ReadCloser, error)

// ResponseTransform adapts an upstream response body reader.
// The original body is closed by RunnerHandler.
// The returned reader is closed separately by RunnerHandler
// and its Close method must not close the original body again.

type NonStreamConverter func(io.ReadCloser) ([]byte, error)

var TransformMapping = map[provider.Name]ResponseTransform{
	provider.Openai: PassthroughTransform,
	provider.Gemini: WrapTransform(
		geminiconv.NonStreamConverter,
		geminiconv.NewStreamConverter,
	),
	provider.Claude: WrapTransform(
		claudeconv.NonStreamConverter,
		claudeconv.NewStreamConverter,
	),

	provider.Xai:      PassthroughTransform,
	provider.Deepseek: PassthroughTransform,
}

func PassthroughTransform(body io.ReadCloser, _ bool) (io.ReadCloser, error) {
	return io.NopCloser(body), nil
}

func WrapTransform[T sse.StreamConverter](nonStream NonStreamConverter, streamFactory func() T) ResponseTransform {
	return func(body io.ReadCloser, isStream bool) (io.ReadCloser, error) {
		if !isStream {
			dataBytes, err := nonStream(body)
			if err != nil {
				return nil, err
			}
			return io.NopCloser(bytes.NewReader(dataBytes)), nil
		}

		streamHandler := streamFactory()
		reader := sse.TransformStream(body, streamHandler)
		return reader, nil
	}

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

		//===============================
		//printReader, fn := debugutils.PrintTeeSSE(reader)
		//===============================
		buf := bufio.NewReader(reader)

		//defer fn()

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
				yield(nil, fmt.Errorf("invalid SSE event boundary: len=%d, raw=%q, readErr=%w",
					len(event), event, err))
				return
			}

			if !yield(event, nil) {
				return
			}
		}

	}
}
