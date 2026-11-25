package appcontext

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func LoadEnv(rootPath string) (map[string]string, error) {
	envPath := filepath.Join(rootPath, ".env")

	dataBytes, err := os.ReadFile(envPath)
	if err != nil {
		return nil, err
	}

	dataStr := string(dataBytes)
	if dataStr == "" {
		return nil, fmt.Errorf("the '.env' configuration is empty; please check it and try again")
	}

	keyMap := make(map[string]string)

	for line := range strings.SplitSeq(dataStr, "\n") {

		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		name, key, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("'provider Env' is invalid; please check and retry")
		}
		name = strings.TrimSpace(strings.ToLower(name))

		key = strings.TrimSpace(key)

		if len(key) >= 2 {
			if (key[0] == '"' && key[len(key)-1] == '"') || (key[0] == '\'' && key[len(key)-1] == '\'') {
				key = key[1 : len(key)-1]
			}
		}
		if key == "" {
			return nil, fmt.Errorf("the 'provider Env' is invalid; please check and retry")
		}

		keyMap[name] = key
	}
	return keyMap, nil
}
