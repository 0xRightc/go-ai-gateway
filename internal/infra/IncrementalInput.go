package infra

import (
	"slices"
)

func ExtractIncrementalInput(input []map[string]any) []map[string]any {
	start := len(input)

	for _, item := range slices.Backward(input) {
		if item["type"] != "function_call_output" {
			break
		}

		start--
	}

	if start == len(input) {
		return input[len(input)-1:]
	}

	return input[start:]
}
