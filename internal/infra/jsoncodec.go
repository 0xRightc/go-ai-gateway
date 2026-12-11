package infra

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
)

// test_docs: https://github.com/0xRightc/llm-api-payloads/blob/main/bench_test/marshal_test.md

func MarshalOrderlyBody(schema any) ([]byte, error) {
	return json.Marshal(
		schema,
		json.Deterministic(true),
		jsontext.ReorderRawObjects(true),
	)
}
