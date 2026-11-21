package providerRunner

import (
	"bufio"
	"errors"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/geminiConverter"
	"go-ai-gateway/internal/services/streammw"
	"io"
	"iter"
)

type RunnerFunc func(*appcontext.AppCtx, schemas.Request) iter.Seq2[[]byte, error]

var RunnerMapping = map[provider.Name]RunnerFunc{
	provider.Openai: OpenaiRunner,
	provider.Gemini: GeminiRunner,
}

func OpenaiRunner(appCtx *appcontext.AppCtx, dto schemas.Request) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		resp, err := appCtx.Client.DoRun(dto)
		if err != nil {
			yield(nil, err)
			return
		}

		defer func() {
			_ = resp.Body.Close()
		}()

		if !dto.Stream {
			dataBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				yield(nil, err)
				return
			}

			yield(dataBytes, nil)
			return
		}

		buf := bufio.NewReader(resp.Body)
		for {
			if dto.ReqCtx.Err() != nil {
				return
			}

			line, err := buf.ReadBytes('\n')

			if err != nil {
				if errors.Is(err, io.EOF) {
					if len(line) > 0 {
						yield(line, nil)
					}
					return
				}

				yield(nil, err)
				return

			}

			if !yield(line, nil) {
				return
			}
		}
	}
}

func GeminiRunner(appCtx *appcontext.AppCtx, dto schemas.Request) iter.Seq2[[]byte, error] {
	return func(yield func([]byte, error) bool) {
		resp, err := appCtx.Client.DoRun(dto)
		if err != nil {
			yield(nil, err)
			return
		}

		defer func() {
			_ = resp.Body.Close()
		}()

		if !dto.Stream {
			dataBytes, err := geminiConverter.NonStreamMW(resp.Body)
			if err != nil {
				yield(nil, err)
				return
			}
			yield(dataBytes, nil)
			return
		}

		handle := geminiConverter.NewGeminiMiddleware()
		reader := streammw.StreamMW(resp.Body, handle)

		buf := bufio.NewReader(reader)
		defer func() {
			_ = reader.Close()
		}()

		for {
			if dto.ReqCtx.Err() != nil {
				return
			}

			line, err := buf.ReadBytes('\n')
			if len(line) > 0 {
				if !yield(line, nil) {
					return
				}
			}

			if err != nil {
				if !errors.Is(err, io.EOF) {
					yield(nil, err)
				}
				return
			}
		}

	}
}
