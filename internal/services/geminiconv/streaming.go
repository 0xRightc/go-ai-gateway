package geminiconv

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/services/sse"
)

type ItemType string

const (
	ItemFunc    ItemType = "function_call"
	ItemText    ItemType = "model_output"
	ItemThought ItemType = "thought"
)

type GeminiMwState struct {
	nextOutputIndex int64

	EventType ItemType

	InitialArgs jsontext.Value
	ItemID      string
	Name        string
	CallID      string
	buf         bytes.Buffer

	ThoughtSignature string
}

type dataRoute struct {
	EventType string         `json:"event_type"`
	Extra     jsontext.Value `json:",embed"`
}

type StartRoute struct {
	Index int64 `json:"index"`
	Step  struct {
		Type  string         `json:"type"`
		Extra jsontext.Value `json:",embed"`
	} `json:"step"`
}

type DeltaRoute struct {
	Index int64 `json:"index"`
	Delta struct {
		Type  string         `json:"type"`
		Extra jsontext.Value `json:",embed"`
	} `json:"delta"`
}

type GeminiStreamConverter struct {
	state          map[int64]*GeminiMwState
	allowLoss      map[int64]struct{}
	CompletedEvent []byte

	NextOutPutIndex int64
}

func NewStreamConverter() *GeminiStreamConverter {
	return &GeminiStreamConverter{
		state:     make(map[int64]*GeminiMwState),
		allowLoss: make(map[int64]struct{}),
	}
}

func (m *GeminiStreamConverter) allocateOutputIndex() int64 {
	index := m.NextOutPutIndex
	m.NextOutPutIndex++
	return index
}

func (m *GeminiStreamConverter) Translate(line []byte) ([]byte, bool, error) {
	if len(m.CompletedEvent) != 0 {
		after, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			return nil, false, fmt.Errorf("no data")
		}

		if bytes.Equal(bytes.TrimSpace(after), []byte("[DONE]")) {
			return m.CompletedEvent, true, nil
		}

		return nil, false, fmt.Errorf("unexpected SSE event after completed (expected [DONE]): %s", string(after))
	}

	routeData, err := sse.ParseSSEEvent[dataRoute](line)
	if err != nil {
		return nil, false, err
	}

	switch routeData.EventType {

	case "error":
		return ConverterGeminiEvent[ErrorGemini](routeData.Extra)

	case "interaction.created":

		return ConverterGeminiEvent[GeminiCreated](routeData.Extra)

	case "interaction.status_update":

		return ConverterGeminiEvent[GeminiUpdated](routeData.Extra)

	case "step.start":
		/*
			Gemini Interactions SSE function_call argument streaming behavior:

			1. step.start:
			   `arguments` is a JSON object (observed initial value: {}).

			2. step.delta / arguments_delta:
			   `arguments` is a JSON string carrying partial JSON text chunks.
			   The client must accumulate deltas to reconstruct the complete arguments;
			   a single delta is not guaranteed to be a complete JSON object.

			3. step.stop:
			   Does not provide a final arguments snapshot; the client must assemble it.

			Edge case (parameterless tool calls):
			A zero-argument tool call may emit only step.start (with arguments: {}) and
			step.stop without any arguments_delta events. Relying solely on the delta
			buffer would yield an empty string instead of a valid empty JSON object {}.

			Therefore, initial arguments and delta chunks must be tracked separately:
			- Use accumulated deltas when non-empty.
			- Fall back to the initial arguments from step.start when no deltas arrive.
			- Never concatenate the initial object with delta chunks directly.

			This provider-specific behavior is normalized here in the converter layer so
			it does not leak into shared ToolCollector or ToolCore logic.
		*/
		startData, err := sse.ParseSSEEvent[StartRoute](routeData.Extra)
		if err != nil {
			return nil, false, err
		}

		switch startData.Step.Type {
		// Skip native Google Search steps and record their indices in allowLoss so their step.stop events are ignored.
		case "google_search_call", "google_search_result":
			m.allowLoss[startData.Index] = struct{}{}
			return nil, false, nil

		case "thought":
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			nextIndex := m.allocateOutputIndex()

			rsID := buildHexID("rs_")
			m.state[startData.Index] = &GeminiMwState{
				nextOutputIndex: nextIndex,
				EventType:       ItemThought,
				ItemID:          rsID,
			}

			return GeminiThought{RsID: rsID, Index: nextIndex}.GeminiTo()

		case "model_output":
			// Providers should never reuse an active step index.
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			nextIndex := m.allocateOutputIndex()

			msgID := buildHexID("msg_")

			m.state[startData.Index] = &GeminiMwState{nextOutputIndex: nextIndex, ItemID: msgID, EventType: ItemText}

			return GeminiTextStart{Index: nextIndex, MsgID: msgID}.GeminiTo()

		// Gemini often delivers full function_call arguments in a single step.delta event,
		// but this is not guaranteed; treat arguments as incremental deltas by default.
		case "function_call":
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			nextIndex := m.allocateOutputIndex()

			fcID := buildHexID("fc_")
			data, err := sse.ParseSSEEvent[GeminiStartFunc](startData.Step.Extra)
			if err != nil {
				return nil, false, err
			}

			data.Index = nextIndex
			data.FcID = fcID

			m.state[startData.Index] = &GeminiMwState{
				nextOutputIndex: nextIndex,
				EventType:       ItemFunc,
				ItemID:          fcID,
				CallID:          data.CallID,
				Name:            data.Name,
				InitialArgs:     data.Arguments,
			}

			return data.GeminiTo()

		default:
			return nil, false, fmt.Errorf(
				"unknown/unrecognized type encountered by gateway. start_type: %s", startData.Step.Type)

		}

	case "step.delta":
		deltaData, err := sse.ParseSSEEvent[DeltaRoute](routeData.Extra)
		if err != nil {
			return nil, false, err
		}

		switch deltaData.Delta.Type {
		case "google_search_call", "google_search_result", "text_annotation_delta":
			return nil, false, nil

		case "thought_summary":
			schema, err := sse.ParseSSEEvent[GeminiSummaryDelta](routeData.Extra)
			if err != nil {
				return nil, false, err
			}

			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("thought_summary no state for delta index")
			}

			state.buf.WriteString(schema.Delta.Content.Text)

			schema.ItemID = state.ItemID
			schema.Index = state.nextOutputIndex
			return schema.GeminiTo()

		case "thought_signature":
			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("thought_signature no state for delta index")
			}

			schema, err := sse.ParseSSEEvent[GeminiThoughtSignature](routeData.Extra)
			if err != nil {
				return nil, false, err
			}

			state.ThoughtSignature = schema.Delta.Signature
			return nil, false, nil

		case "text":
			textData, err := sse.ParseSSEEvent[GeminiDeltaText](deltaData.Delta.Extra)
			if err != nil {
				return nil, false, err
			}
			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("index %d: missing incremental state", deltaData.Index)
			}
			if state.EventType != ItemText {
				return nil, false, fmt.Errorf(
					"index %d: received text delta for non-text state", deltaData.Index,
				)
			}

			textData.ItemID = state.ItemID
			textData.Index = deltaData.Index
			textData.Index = state.nextOutputIndex

			state.buf.WriteString(textData.Text)

			return textData.GeminiTo()

		case "arguments_delta":
			funcData, err := sse.ParseSSEEvent[GeminiDeltaFunc](deltaData.Delta.Extra)
			if err != nil {
				return nil, false, err
			}
			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("index %d: missing incremental state", deltaData.Index)
			}
			if state.EventType != ItemFunc {
				return nil, false, fmt.Errorf("state type mismatch for delta index: expected function_call")
			}

			funcData.ItemID = state.ItemID
			funcData.Index = deltaData.Index
			funcData.Index = state.nextOutputIndex

			state.buf.WriteString(funcData.Arguments)

			return funcData.GeminiTo()

		default:
			return nil, false, fmt.Errorf(
				"unknown/unrecognized type encountered by gateway. delta_type: %s", deltaData.Delta.Type)
		}

	case "step.stop":
		var stopIndex struct {
			Index int64 `json:"index"`
		}
		if err := json.Unmarshal(routeData.Extra, &stopIndex); err != nil {
			return nil, false, err
		}

		state, ok := m.state[stopIndex.Index]
		if !ok {
			if _, allowed := m.allowLoss[stopIndex.Index]; allowed {
				delete(m.allowLoss, stopIndex.Index)
				return nil, false, nil
			}

			return nil, false, fmt.Errorf(
				"stop event received for unknown index: %d", stopIndex.Index,
			)
		}

		delete(m.state, stopIndex.Index)
		switch state.EventType {
		case ItemText:
			textData := GeminiTextStop{
				Index:  state.nextOutputIndex,
				ItemID: state.ItemID,
				Text:   state.buf.String(),
			}

			return textData.GeminiTo()

		case ItemFunc:
			bufStr := state.buf.String()
			if len(bufStr) == 0 {
				bufStr = string(state.InitialArgs)
			}

			funcData := GeminiFuncStop{
				OutputIndex: state.nextOutputIndex,
				Item: GeminiFuncItemDone{
					ID:        state.ItemID,
					Arguments: bufStr,
					CallID:    state.CallID,
					Name:      state.Name,
				},
			}

			return funcData.GeminiTo()

		case ItemThought:
			summarySchema := GeminiSummaryStop{
				Index:     state.nextOutputIndex,
				Delta:     state.buf.String(),
				ItemID:    state.ItemID,
				SignaTrue: state.ThoughtSignature,
			}

			return summarySchema.GeminiTo()

		default:
			return nil, false, fmt.Errorf(
				"unsupported step type: %s", state.EventType,
			)

		}

	case "interaction.completed":
		var CompletedData GeminiComplete
		if err := json.Unmarshal(routeData.Extra, &CompletedData); err != nil {
			return nil, false, err
		}

		completedLine, ok, err := CompletedData.GeminiTo()
		if err != nil {
			return nil, false, err
		}

		if !ok {
			return nil, false, nil
		}

		m.CompletedEvent = completedLine
		return nil, true, nil

	default:
		return nil, false, fmt.Errorf(
			"unknown/unrecognized type encountered by gateway. event_type: %s", routeData.EventType)

	}

}

func (m *GeminiStreamConverter) ConvertRun(line []byte) ([]byte, bool, error) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return nil, false, nil
	}

	return m.Translate(line)
}
