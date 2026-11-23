package sse

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
)

func ParseSSEEvent[T any](line []byte) (T, error) {
	var data T

	if after, ok := bytes.CutPrefix(bytes.TrimSpace(line), []byte("data:")); ok {
		if len(bytes.TrimSpace(after)) == 0 {
			return data, fmt.Errorf("invalid data")
		}

		line = bytes.TrimSpace(after)
	}

	if err := json.Unmarshal(line, &data); err != nil {
		return data, err
	}

	return data, nil
}
