package appcontext

import (
	"fmt"
	"go-ai-gateway/internal/provider"
	"os"
	"path/filepath"
	"strings"
)

func buildProviderKey(rootPath string) (map[provider.Name]string, error) {
	envFile := filepath.Join(rootPath, ".env")

	dataByte, err := os.ReadFile(envFile)
	if err != nil {
		return nil, fmt.Errorf(".env文件读取错误 \nerror：%w", err)
	}

	data := string(dataByte)
	if data == "" {
		return nil, fmt.Errorf("env文件为空,检查后重试")
	}

	keyMap := make(map[provider.Name]string)

	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}

		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)

		if len(val) >= 2 {
			if (val[0] == '"' && val[len(val)-1] == '"') ||
				(val[0] == '\'' && val[len(val)-1] == '\'') {
				val = val[1 : len(val)-1]
			}
		}

		keyMap[provider.Name(strings.ToLower(key))] = val

	}

	return keyMap, nil

}
