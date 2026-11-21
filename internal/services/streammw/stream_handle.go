package streammw

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/debug"
)

type HandleStreamMW interface {
	ConvertRun(line []byte) ([]byte, bool, error)
}

func StreamMW[T HandleStreamMW](resp io.ReadCloser, handle T) io.ReadCloser {
	reader, writer := io.Pipe()

	go func() {
		defer func() {
			if p := recover(); p != nil {
				err := fmt.Errorf("panic: %v", p)
				slog.Error("GeminiMiddleware err",
					"error", err,
					"stack", string(debug.Stack()))

				_ = writer.CloseWithError(err)
			}

			_ = writer.Close()
		}()

		buf := bufio.NewReader(resp)

		for {
			line, readErr := buf.ReadBytes('\n')

			if len(line) > 0 {
				newLine, isPush, err := handle.ConvertRun(line)
				if err != nil {
					_ = writer.CloseWithError(err)
					return
				}

				if isPush {
					if _, err := writer.Write(newLine); err != nil {
						_ = writer.CloseWithError(err)
						return
					}
				}
			}

			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					_ = writer.CloseWithError(readErr)
				}

				return
			}
		}

	}()

	return reader
}
