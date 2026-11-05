package providerRunner

import (
	"bufio"
	"errors"
	"go-ai-gateway/internal/appcontext"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"iter"
)

type RunnerFunc func(*appcontext.AppCtx, schemas.Request) iter.Seq2[[]byte, error]

var RunnerMapping = map[provider.Name]RunnerFunc{
	provider.Openai: OpenaiRunner,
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
			dattaBytes, err := io.ReadAll(resp.Body)
			if err != nil {
				yield(nil, err)
				return
			}

			yield(dattaBytes, nil)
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
