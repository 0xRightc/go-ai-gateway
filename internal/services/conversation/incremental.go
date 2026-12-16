package conversation

import (
	"encoding/json/jsontext"
	"fmt"
	"go-ai-gateway/internal/services/geminiconv"
	"maps"
	"slices"
)

type IncrementalItemMeta struct {
	CallID   string
	IsOutput bool
	IsSkip   bool
}

func ResolveOpenaiItem(item map[string]jsontext.Value) (IncrementalItemMeta, error) {
	itemType, err := jsontext.AppendUnquote(nil, item["type"])
	if err != nil {
		return IncrementalItemMeta{}, fmt.Errorf("ResolveOpenaiItem responses pb error parsing item itemType : %w", err)
	}

	switch string(itemType) {
	case "function_call", "reasoning":
		return IncrementalItemMeta{IsSkip: true}, nil

	case "function_call_output":
		callID, err := jsontext.AppendUnquote(nil, item["call_id"])
		if err != nil {
			return IncrementalItemMeta{}, fmt.Errorf("ResolveOpenaiItem responses pb invalid call_id: %w", err)
		}
		return IncrementalItemMeta{IsOutput: true, CallID: string(callID)}, nil

	default:
		return IncrementalItemMeta{}, nil
	}
}

func ResolveGeminiItem(item geminiconv.InputItemToGemini) (IncrementalItemMeta, error) {
	switch item.Type {
	case "function_call":
		return IncrementalItemMeta{IsSkip: true}, nil

	case "function_result":
		if item.CallID == nil || *item.CallID == "" {
			return IncrementalItemMeta{}, fmt.Errorf("invalid Gemini function_result call_id")
		}
		return IncrementalItemMeta{IsOutput: true, CallID: *item.CallID}, nil

	default:
		return IncrementalItemMeta{}, nil
	}
}

func ExtractIncrementalInput[T any](input []T, pendingCallIDs []any, resolveFunc func(T) (IncrementalItemMeta, error)) ([]T, error) {
	if len(input) == 0 {
		return nil, fmt.Errorf("input is empty")
	}

	if len(pendingCallIDs) == 0 {
		return input[len(input)-1:], nil
	}

	pending := make(map[string]struct{}, len(pendingCallIDs))
	for _, rawID := range pendingCallIDs {
		id, ok := rawID.(string)
		if !ok || id == "" {
			return nil, fmt.Errorf("invalid pending call_id")
		}
		pending[id] = struct{}{}
	}

	if len(pending) != len(pendingCallIDs) {
		return nil, fmt.Errorf("duplicate pending call IDs")
	}

	write := len(input)

	for read := range slices.Backward(input) {
		itemMeta, err := resolveFunc(input[read])
		if err != nil {
			return nil, err
		}

		if itemMeta.IsSkip {
			continue
		}

		if itemMeta.IsOutput {
			if _, ok := pending[itemMeta.CallID]; !ok {
				return nil, fmt.Errorf("unexpected or duplicate call_id: %q", itemMeta.CallID)
			}

			delete(pending, itemMeta.CallID)
		}

		write--
		input[write] = input[read]

		if len(pending) == 0 {
			break
		}
	}

	if len(pending) != 0 {
		return nil, fmt.Errorf(
			"missing function call outputs: %v",
			slices.Sorted(maps.Keys(pending)),
		)
	}

	return input[write:], nil
}
