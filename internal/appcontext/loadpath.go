package appcontext

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func loadPath() (string, error) {
	rootPath := strings.TrimSpace(os.Getenv("ROOT_PATH"))
	if rootPath == "" {
		var err error

		rootPath, err = os.Getwd()
		if err != nil {
			return "", fmt.Errorf("os.Getwd(): %w", err)
		}
	}

	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return "", fmt.Errorf("filepath.Abs(): %w", err)
	}

	info, err := os.Stat(rootPath)
	if err != nil {
		return "", fmt.Errorf("os.Stat(): %w", err)
	}

	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", rootPath)
	}

	return rootPath, nil
}
