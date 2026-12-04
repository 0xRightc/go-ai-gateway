package gatewaymcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
)

func parseJSON[T any](body any) (T, error) {
	var schema T
	var dataBytes jsontext.Value
	var err error

	switch body := body.(type) {
	case io.Reader:
		dataBytes, err = io.ReadAll(body)
		if err != nil {
			return schema, fmt.Errorf("mcp parseJSON failed to readAll json: %w", err)
		}

	case []byte:
		dataBytes = body

	case jsontext.Value:
		dataBytes = body

	default:
		return schema, fmt.Errorf("mcp parseJSON unsupported type: %T", body)

	}

	if err = json.Unmarshal(dataBytes, &schema); err != nil {
		return schema, fmt.Errorf("mcp parseJSON failed to unmarshal json: %w", err)
	}

	return schema, nil
}
