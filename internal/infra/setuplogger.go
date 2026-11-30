package infra

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

const maxLogSize = 20 * 1024 * 1024

type RotateWriter struct {
	mu   sync.Mutex
	file *os.File

	collapse    bool
	size        int64
	maxBackups  int64
	logFilePath string
}

func (r *RotateWriter) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.file == nil {
		return nil
	}
	err := r.file.Close()
	r.file = nil
	return err
}

func newRotateWriter(rootPath string) (*RotateWriter, error) {
	r := &RotateWriter{
		maxBackups: 5,
	}

	logPath := filepath.Join(rootPath, "logs")
	if err := os.MkdirAll(logPath, 0755); err != nil {
		return nil, fmt.Errorf("create log directory: %w", err)
	}

	logfilePath := filepath.Join(logPath, "debug.log")
	file, err := os.OpenFile(logfilePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}

	info, err := file.Stat()
	if err != nil {
		errClose := file.Close()
		if errClose != nil {
			return nil, fmt.Errorf("init RotateWriter close log file: %w and fileStat err:%w", errClose, err)
		}
		return nil, fmt.Errorf("stat log file: %w", err)
	}

	r.size = info.Size()

	r.file = file
	r.logFilePath = logfilePath
	return r, nil
}

var _ io.WriteCloser = (*RotateWriter)(nil)

func (r *RotateWriter) renaming() error {
	logDir := filepath.Dir(r.logFilePath)
	removeFile := filepath.Join(logDir, fmt.Sprintf("debug.%d.log", r.maxBackups))
	if err := os.Remove(removeFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove log file: %w", err)
	}

	for i := r.maxBackups - 1; i >= 1; i-- {
		oldName := filepath.Join(logDir, fmt.Sprintf("debug.%d.log", i))
		newName := filepath.Join(logDir, fmt.Sprintf("debug.%d.log", i+1))
		if err := os.Rename(oldName, newName); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("rename log file: %w", err)
		}
	}

	return nil
}

func (r *RotateWriter) writeHelper(p []byte) (int, error) {
	n, err := r.file.Write(p)
	r.size += int64(n)
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "write log file failed: %v\n", err)
		return n, err
	}
	return n, nil
}

func (r *RotateWriter) openHelper(path string) (*os.File, error) {
	newFile, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	return newFile, nil
}

func (r *RotateWriter) rollBack() error {
	file, err := r.openHelper(r.logFilePath)
	if err != nil {
		r.collapse = true
		_, _ = fmt.Fprintf(os.Stderr, "file logging permanently disabled: %v\n", err)
		return err
	}

	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		r.collapse = true
		return fmt.Errorf("recover log file stat: %w", err)
	}

	r.file = file
	r.size = info.Size()
	return nil
}

func (r *RotateWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.collapse {
		return len(p), nil
	}

	if r.file == nil {
		return 0, os.ErrClosed
	}

	if r.size < maxLogSize {
		return r.writeHelper(p)
	}

	err := r.renaming()
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "rename log file failed: %v\n", err)
		return r.writeHelper(p)
	}

	oldFileErr := r.file.Close()
	r.file = nil
	if oldFileErr != nil {
		_, _ = fmt.Fprintf(os.Stderr, "close log file failed: %v\n", oldFileErr)
		if err := r.rollBack(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "log-fallback Mode. rollBack Error: %s\n", p)
			return len(p), nil
		}

		return r.writeHelper(p)
	}

	firstBackup := filepath.Join(filepath.Dir(r.logFilePath), "debug.1.log")
	if err := os.Rename(r.logFilePath, firstBackup); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "archive current log file failed: %v\n", err)

		if err := r.rollBack(); err != nil {
			_, _ = fmt.Fprintf(os.Stderr, "log-fallback Mode. Error: %s\n", p)
			return len(p), nil
		}

		return r.writeHelper(p)
	}

	newFile, err := r.openHelper(r.logFilePath)
	if err != nil {
		r.collapse = true
		_, _ = fmt.Fprintf(os.Stderr, "file logging permanently disabled: %v\n", err)
		return len(p), nil
	}

	r.size = 0
	r.file = newFile
	return r.writeHelper(p)
}

func SetupLogger(rootPath string) (func() error, error) {
	rotateWriter, err := newRotateWriter(rootPath)
	if err != nil {
		return nil, fmt.Errorf("open debug.log: %w", err)
	}

	logger := slog.New(
		slog.NewTextHandler(
			io.MultiWriter(os.Stdout, rotateWriter),
			&slog.HandlerOptions{
				Level:     slog.LevelInfo,
				AddSource: true,
			},
		),
	)

	slog.SetDefault(logger)

	logClose := func() error {
		err := rotateWriter.Close()
		if err != nil {
			return fmt.Errorf("logfile: %w", err)
		}
		return nil
	}

	return logClose, nil

}
