package buildbody

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/services/geminiconv"
	"go-ai-gateway/internal/servicescache"
)

func ResolveGeminiMixedTools(
	input []geminiconv.InputItemToGemini,
	parentID string,
	isStateful bool) ([]geminiconv.InputItemToGemini, error) {
	// Compatibility limitation: OpenWebUI currently does not round-trip Gemini thinking blocks and required signatures in full.
	// Stateless Gemini tool continuation requires the complete model call context,
	// which cannot be reliably reconstructed from frontend function_call / function_result payloads alone.
	//
	// Re-enable stateless integration once a frontend that preserves full context is used.

	beforeCache := servicescache.GetToolCache(parentID)

	if beforeCache == nil || len(beforeCache.Local) == 0 {
		return input, nil
	}

	if !isStateful {
		return nil, fmt.Errorf("using Gemini tools in a stateless " +
			"manner is not currently supported; please switch modes and try again")
	}

	if len(input) != len(beforeCache.Remote) {
		return nil, fmt.Errorf(" Gemini tool result count mismatch")
	}

	for _, item := range input {
		if item.Name == nil || item.CallID == nil {
			return nil, fmt.Errorf(" Gemini Remote func_name/func_callID is None")
		}
	}

	for _, item := range beforeCache.Local {
		resultContent, err := json.Marshal(struct {
			Result []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"result"`
		}{
			Result: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{Type: "text", Text: string(item.ResultJSON)},
			},
		})
		if err != nil {
			return nil, err
		}

		result := jsontext.Value(resultContent)

		input = append(input, geminiconv.InputItemToGemini{
			Type:      "function_result",
			Name:      &item.Name,
			CallID:    &item.CallID,
			FuncExtra: &result,
		})
	}

	return input, nil

}
