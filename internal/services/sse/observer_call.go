package sse

import (
	"fmt"
	"go-ai-gateway/internal/schemas"
	"slices"
)

type PendingCallIDs []string

func HandleOutputItemDone(
	eventMetaData EventMetaData,
	pending *PendingCallIDs,
	isLocal func(int) bool,
) (bool, error) {
	doneSchema, err := ParseSSEEvent[schemas.ResponseItemDone](eventMetaData.Data)
	if err != nil {
		return false, err
	}
	switch {
	case doneSchema.Item.Type != "function_call":
		return false, nil

	case doneSchema.Item.CallID == "":
		return false, fmt.Errorf("callID is empty")

	case isLocal != nil && isLocal(doneSchema.OutputIndex):
		return true, nil
	}

	if slices.Contains(*pending, doneSchema.Item.CallID) {
		return false, fmt.Errorf("remote tool Call ID appears repeatedly")
	}
	*pending = append(*pending, doneSchema.Item.CallID)

	return false, nil
}
