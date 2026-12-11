package sse

import (
	"encoding/json/v2"
	"slices"
)

func EncodeEvent(event string, data any) ([]byte, error) {
	eventBytes := []byte("event: " + event + "\n")

	dataBytes, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}

	return slices.Concat(
		eventBytes,
		[]byte("data: "),
		dataBytes,
		[]byte("\n\n"),
	), nil
}
