package buildbody

import (
	"encoding/json/jsontext"
	"fmt"
	"go-ai-gateway/internal/servicescache"
	"slices"
)

// Experimental implementation kept for reference only; do not use in production.
// ResolveOpenaiMixedTools below attempts to reconstruct the original relative order
// of local and remote tool calls based on cached output_index values.
//
// Core idea:
// 1. Merge and sort local and remote tool calls.
// 2. Use existing remote calls as anchors to locate relative positions for local calls.
// 3. Compute insertion offsets on both sides to approximate the original order.
//
// Known issues:
// - output_index and input slice indices belong to different coordinate systems.
// - Inserting elements shifts the actual indices of subsequent elements.
// - Computed target positions can fall outside valid slice insertion bounds.
// - Some original position information is lost, so full ordering cannot be guaranteed.
//
// In practice, tool calls and results only need to be properly paired while satisfying
// protocol ordering constraints; reproducing the provider's exact output order is unnecessary.
// Do not copy this commented implementation into production code.

/*func ResolveOpenaiMixedTools(input []map[string]any, parentID string, hasRespID bool) ([]map[string]any, error) {
	beforeCache := servicescache.GetToolCache(parentID)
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

func ResolveOpenaiMixedTools(input []map[string]jsontext.Value, parentID string, hasRespID bool) ([]map[string]jsontext.Value, error) {
	beforeCache := servicescache.GetToolCache(parentID)
	if beforeCache == nil || len(beforeCache.Local) == 0 {
		return input, nil
	}

	if len(beforeCache.Remote) == 0 {
		return nil, fmt.Errorf("mixed tools expected, but no remote calls")
	}

	var (
		callsCount  int
		outputCount int
	)
	callIndex := -1

scan:
	for idx, item := range slices.Backward(input) {
		value, ok := item["type"]
		if !ok {
			break
		}

		unValue, err := jsontext.AppendUnquote(nil, value)
		if err != nil {
			return nil, fmt.Errorf("resolveOpenaiMixedTools error %w", err)
		}

		switch string(unValue) {
		case "function_call":
			callsCount++
			if callIndex == -1 {
				callIndex = idx
			}
		case "function_call_output":
			outputCount++

		default:
			break scan
		}
	}

	remoteCount := len(beforeCache.Remote)
	if outputCount != remoteCount {
		return nil, fmt.Errorf("remote tool OutputCount mismatch")
	}

	if !hasRespID {
		if callIndex == -1 ||
			callsCount != remoteCount {
			return nil, fmt.Errorf("remote stateless tool count mismatch")
		}
	}

	var calls []map[string]jsontext.Value
	var callsOutput []map[string]jsontext.Value

	for _, tool := range beforeCache.Local {
		callID, err := jsontext.AppendQuote(nil, tool.CallID)
		if err != nil {
			return nil, fmt.Errorf("MixedTools callId OpenAI AppendQuote  error %w", err)
		}

		resultJSON, err := jsontext.AppendQuote(nil, tool.ResultJSON)
		if err != nil {
			return nil, fmt.Errorf("MixedTools resultJSON OpenAI AppendQuote error %w", err)
		}

		callsOutput = append(callsOutput, map[string]jsontext.Value{
			"type":    jsontext.Value(`"function_call_output"`),
			"call_id": callID,
			"output":  resultJSON,
		})

		if !hasRespID {
			fcID, err := jsontext.AppendQuote(nil, tool.FcID)
			if err != nil {
				return nil, fmt.Errorf("MixedTools fcID OpenAI AppendQuote error %w", err)
			}

			toolName, err := jsontext.AppendQuote(nil, tool.Name)
			if err != nil {
				return nil, fmt.Errorf("MixedTools toolName OpenAI AppendQuote error %w", err)
			}

			argsJSON, err := jsontext.AppendQuote(nil, tool.ArgsJSON)
			if err != nil {
				return nil, fmt.Errorf("MixedTools argsJSON OpenAI AppendQuote error %w", err)
			}

			calls = append(calls, map[string]jsontext.Value{
				"type":      jsontext.Value(`"function_call"`),
				"id":        fcID,
				"call_id":   callID,
				"name":      toolName,
				"arguments": argsJSON,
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
