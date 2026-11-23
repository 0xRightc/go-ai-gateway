package buildbody

import (
	"fmt"
	"go-ai-gateway/internal/servicesCache"
	"slices"
)

// 该函数为作者花活
// ResolveOpenaiMixedTools 尝试根据缓存的 output_index，
// 重建 Local 与 Remote 工具调用的原始相对顺序。
//
// 研究性实现，非生产逻辑，请勿直接复用。
//
// 核心思路：
// 1. 合并并排序 Local、Remote 工具调用。
// 2. 以已有 Remote 调用为锚点，定位 Local 的相对位置。
// 3. 通过左右偏移计算插入位置，尝试恢复原始调用顺序。
//
// 已知问题：
// - output_index 与 input 索引属于不同坐标系。
// - 插入操作会改变后续元素的实际索引。
// - 目标位置可能超出当前 Slice 的合法插入范围。
// - 部分原始位置信息丢失，无法保证完整顺序可恢复。
//
// 实际业务只需保证工具调用与结果正确关联，并满足协议的顺序约束，
// 不必严格复刻 Provider 的原始输出顺序。
// 不要直接抄去用,属于坟头蹦迪

/*func ResolveOpenaiMixedTools(input []map[string]any, parentID string, hasRespID bool) ([]map[string]any, error) {
	beforeCache := servicesCache.GetToolCache(parentID)
	if beforeCache == nil || len(beforeCache.Local) == 0 {
		return input, nil
	}

	sortTools := slices.SortedFunc(
		slices.Values(
			append(beforeCache.Remote, beforeCache.Local...)),
		func(a, b schemas.CollectTool) int {

			return cmp.Compare(a.Index, b.Index)
		})

	newInput := slices.Clone(input)

	remoteCallCount := 0
	remoteOutputCount := 0
	var finalRemote struct {
		callAsInputIndex   *int
		outputAsInputIndex *int
		AsSortedIndex      *int
		callID             string
	}

	for idx, item := range slices.Backward(newInput) {
		value, ok := item["type"]
		if !ok {
			break
		}

		switch value {
		case "function_call":
			remoteCallCount++
			if finalRemote.callAsInputIndex == nil {
				finalRemote.callAsInputIndex = &idx
				finalRemote.callID = item["call_id"].(string)
			}
			continue
		case "function_call_output":
			remoteOutputCount++
			if finalRemote.outputAsInputIndex == nil && item["call_id"] == finalRemote.callID {
				finalRemote.outputAsInputIndex = &idx
			}
			continue

		default:
			break
		}

	}

	remoteCount := len(beforeCache.Remote)
	if remoteCount != remoteCallCount || remoteCount != remoteOutputCount {
		return nil, fmt.Errorf("remote tool count mismatch")
	}

	remoteTools := make([]string, 0, len(beforeCache.Remote))
	for _, item := range beforeCache.Remote {
		remoteTools = append(remoteTools, item.CallID)
	}

	asSortedIndex := slices.IndexFunc(sortTools, func(item schemas.CollectTool) bool {
		return item.CallID == finalRemote.callID
	})
	if asSortedIndex == -1 {
		return nil, fmt.Errorf("sort tool index mismatch")
	}
	finalRemote.AsSortedIndex = &asSortedIndex

	for idx, item := range sortTools {
		var offsetIndex int

		switch {
		case idx < *finalRemote.AsSortedIndex:
			if slices.Contains(remoteTools, item.CallID) {
				continue
			}

			lIndex := *finalRemote.AsSortedIndex - idx
			offsetIndex = *finalRemote.outputAsInputIndex - lIndex

		case idx > *finalRemote.AsSortedIndex:
			if slices.Contains(remoteTools, item.CallID) {
				continue
			}

			rIndex := idx - *finalRemote.AsSortedIndex
			offsetIndex = *finalRemote.outputAsInputIndex + rIndex

		default:
			continue
		}

		newInput = slices.Insert(newInput, offsetIndex, map[string]any{
			"type":    "function_call_output",
			"call_id": item.CallID,
			"output":  string(item.ResultJSON),
		})

		newInput = slices.Insert(newInput, offsetIndex, map[string]any{
			"type":      "function_call",
			"id":        item.FcID,
			"call_id":   item.CallID,
			"name":      item.Name,
			"arguments": string(item.ArgsJSON),
		})
	}

	return newInput, nil

}*/

func ResolveOpenaiMixedTools(input []map[string]any, parentID string, hasRespID bool) ([]map[string]any, error) {
	beforeCache := servicesCache.GetToolCache(parentID)
	if beforeCache == nil || len(beforeCache.Local) == 0 {
		return input, nil
	}

	if len(beforeCache.Remote) == 0 {
		return nil, fmt.Errorf("mixed tools expected, but no remote calls")
	}

	var (
		callsCount  int
		OutputCount int
	)
	callIndex := -1

scan:
	for idx, item := range slices.Backward(input) {
		value, ok := item["type"]
		if !ok {
			break
		}

		switch value {
		case "function_call":
			callsCount++
			if callIndex == -1 {
				callIndex = idx
			}
		case "function_call_output":
			OutputCount++

		default:
			break scan
		}
	}

	remoteCount := len(beforeCache.Remote)
	if OutputCount != remoteCount {
		return nil, fmt.Errorf("remote tool OutputCount mismatch")
	}

	if !hasRespID {
		if callIndex == -1 ||
			callsCount != remoteCount {
			return nil, fmt.Errorf("remote stateless tool count mismatch")
		}
	}

	var calls []map[string]any
	var callsOutput []map[string]any

	for _, tool := range beforeCache.Local {
		callsOutput = append(callsOutput, map[string]any{
			"type":    "function_call_output",
			"call_id": tool.CallID,
			"output":  string(tool.ResultJSON),
		})

		if !hasRespID {
			calls = append(calls, map[string]any{
				"type":      "function_call",
				"id":        tool.FcID,
				"call_id":   tool.CallID,
				"name":      tool.Name,
				"arguments": string(tool.ArgsJSON),
			})
		}
	}

	newInput := slices.Clone(input)

	if !hasRespID {
		newInput = slices.Insert(newInput, callIndex, calls...)
	}
	newInput = append(newInput, callsOutput...)

	return newInput, nil

}
