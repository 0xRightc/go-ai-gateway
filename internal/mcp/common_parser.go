package mcp

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
)

func ParserHandler[T any](bodyData any) (T, error) {
	var (
		schemaData T
		dataBytes  jsontext.Value
		err        error
	)

	switch bodyData := bodyData.(type) {

	case io.Reader:
		dataBytes, err = io.ReadAll(bodyData)

	case io.ReadCloser:
		dataBytes, err = io.ReadAll(bodyData)

	case []byte:
		dataBytes = bodyData

	case jsontext.Value:
		dataBytes = bodyData

	default:
		return schemaData, fmt.Errorf("[MCP]ParserHandler unknown type: %T", bodyData)
	}

	if err != nil {
		return schemaData, fmt.Errorf("[MCP]ParserHandler: %w", err)
	}

	if err := json.Unmarshal(dataBytes, &schemaData); err != nil {
		return schemaData, fmt.Errorf("[MCP]ParserHandler Unmarshal: %w", err)
	}

	return schemaData, nil

}
