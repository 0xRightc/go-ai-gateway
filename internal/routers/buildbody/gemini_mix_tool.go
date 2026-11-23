package buildbody

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/servicesCache"
	"slices"
)

func ResolveGeminiMixedTools(
	input []InputItemToGemini,
	parentID string,
	isStateful bool) ([]InputItemToGemini, error) {
	// 兼容性限制：当前 OpenWebUI 不完整回传 Gemini Thinking 及其必要签名。
	// Gemini 无状态工具续接要求保留完整的模型调用上下文，
	// 仅凭前端回传的 function_call / function_result 无法可靠重建。
	//
	// Gateway 已保留无状态工具调用的合并逻辑，但当前数据链路
	// 不满足协议要求，因此暂时禁用该分支。
	// 此限制并非 Gemini 不支持无状态工具调用，也非 Gateway 未实现合并逻辑。
	// 后续接入能够完整回传上下文的前端时，可重新评估并开放。

	beforeCache := servicesCache.GetToolCache(parentID)

	if beforeCache == nil || len(beforeCache.Local) == 0 {
		return input, nil
	}

	// 阻断无状态
	if !isStateful {
		return nil, fmt.Errorf(" Gemini 无状态下不支持混合 Tool 调用")
	}

	if len(beforeCache.Remote) == 0 {
		return nil, fmt.Errorf("mixed tools expected, but no remote calls")
	}

	var (
		callCount   int
		resultCount int
	)

	callIndex := -1

scan:
	for idx, item := range slices.Backward(input) {

		switch item.Type {
		case "function_call":
			if callIndex == -1 {
				callIndex = idx
			}
			callCount++

		case "function_result":
			resultCount++

		default:
			break scan
		}
	}

	if len(beforeCache.Remote) != resultCount {
		return nil, fmt.Errorf("remote tool OutputCount mismatch")
	}

	if !isStateful {
		if callIndex == -1 || callCount != resultCount {
			return nil, fmt.Errorf("mixed tools expected, but call count mismatch")
		}
	}

	var call []InputItemToGemini
	var result []InputItemToGemini

	for _, tool := range beforeCache.Local {
		resultItems, err := json.Marshal(struct {
			ID     string `json:"id"`
			Result []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"result"`
		}{
			ID: tool.CallID,
			Result: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{Type: "text", Text: string(tool.ResultJSON)},
			},
		})

		if err != nil {
			return nil, err
		}

		resultValue := jsontext.Value(resultItems)
		result = append(result, InputItemToGemini{
			Type:      "function_result",
			Content:   nil,
			FuncExtra: &resultValue,
		})

		if !isStateful {
			callItem, err := json.Marshal(struct {
				ID        string         `json:"id"`
				Name      string         `json:"name"`
				Arguments jsontext.Value `json:"arguments"`
			}{
				ID:        tool.CallID,
				Name:      tool.Name,
				Arguments: tool.ArgsJSON,
			})
			if err != nil {
				return nil, err
			}

			callValue := jsontext.Value(callItem)
			call = append(call, InputItemToGemini{
				Type:      "function_call",
				Content:   nil,
				FuncExtra: &callValue,
			})
		}
	}

	newInput := slices.Clone(input)
	if !isStateful {
		newInput = slices.Insert(newInput, callIndex, call...)
	}

	newInput = append(newInput, result...)

	return newInput, nil

}
