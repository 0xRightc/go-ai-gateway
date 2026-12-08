package buildbody

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/services/geminiConverter"
	"go-ai-gateway/internal/servicesCache"
)

func ResolveGeminiMixedTools(
	input []geminiConverter.InputItemToGemini,
	parentID string,
	isStateful bool) ([]geminiConverter.InputItemToGemini, error) {
	// 兼容性限制：当前 OpenWebUI 不完整回传 Gemini Thinking 及其必要签名。
	// Gemini 无状态工具续接要求保留完整的模型调用上下文，
	// 仅凭前端回传的 function_call / function_result 无法可靠重建。
	//
	// 后续接入能够完整回传上下文的前端时，重建无状态接入。

	beforeCache := servicesCache.GetToolCache(parentID)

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

		input = append(input, geminiConverter.InputItemToGemini{
			Type:      "function_result",
			Name:      &item.Name,
			CallID:    &item.CallID,
			FuncExtra: &result,
		})
	}

	return input, nil

}
