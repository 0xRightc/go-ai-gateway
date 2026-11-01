package infra

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

func SetupLogger(rootPath string) (func(), error) {
	logPath := filepath.Join(rootPath, "logs")
	if err := os.MkdirAll(logPath, 0755); err != nil {
		return nil, fmt.Errorf("mkdir logs: %w", err)
	}

	file, err := os.OpenFile(filepath.Join(logPath, "debug.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, fmt.Errorf("open debug.log: %w", err)
	}

	logger := slog.New(
		slog.NewTextHandler(
			io.MultiWriter(os.Stdout, file),
			&slog.HandlerOptions{
				Level:     slog.LevelInfo,
				AddSource: true,
			},
		),
	)

	slog.SetDefault(logger)

	logClose := func() {
		err := file.Close()
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "logfile 关闭异常:", err)
		}
	}

	return logClose, nil

}
