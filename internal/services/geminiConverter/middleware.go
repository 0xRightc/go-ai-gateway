package geminiConverter

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
)

type GeminiMwState struct {
	Index  int64
	IsFunc bool

	ItemID string
	Name   string
	CallID string
	buf    bytes.Buffer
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

type GeminiMiddleware struct {
	state          map[int64]*GeminiMwState
	allowLoss      map[int64]struct{}
	CompletedEvent []byte
}

func NewGeminiMiddleware() *GeminiMiddleware {
	return &GeminiMiddleware{
		state:     make(map[int64]*GeminiMwState),
		allowLoss: make(map[int64]struct{}),
	}
}

func parseSSEEvent[T any](line []byte) (T, error) {
	var data T

	line = bytes.TrimSpace(line)
	if after, ok := bytes.CutPrefix(line, []byte("data:")); ok {
		line = bytes.TrimSpace(after)

		if len(line) == 0 {
			return data, fmt.Errorf("no data")
		}
	}

	if err := json.Unmarshal(line, &data); err != nil {
		return data, err
	}
	return data, nil
}

func (m *GeminiMiddleware) Translate(line []byte) ([]byte, bool, error) {
	if len(m.CompletedEvent) != 0 {
		after, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			return nil, false, fmt.Errorf("no data")
		}

		if bytes.Contains(bytes.TrimSpace(after), []byte("[DONE]")) {
			return m.CompletedEvent, true, nil
		}

		return nil, false, fmt.Errorf("SSE事件混乱,Completed后出现非Done事件, %s", string(after))
	}

	routeData, err := parseSSEEvent[dataRoute](line)
	if err != nil {
		return nil, false, err
	}

	switch routeData.EventType {

	case "error":
		return ConverterError(line)

	case "interaction.created":

		return ConverterGeminiEvent[GeminiCreated](routeData.Extra)

	case "interaction.status_update":

		return ConverterGeminiEvent[GeminiUpdated](routeData.Extra)

	case "step.start":
		startData, err := parseSSEEvent[StartRoute](routeData.Extra)
		if err != nil {
			return nil, false, err
		}

		switch startData.Step.Type {
		// thinking block 在未找到不依赖openWebui且找到合适得存储方案时,暂不处理
		case "thought", "google_search_call", "google_search_result":
			m.allowLoss[startData.Index] = struct{}{}
			return nil, false, nil

		case "model_output":
			// 所有Provider 理论上不可能发生重复Index的情况
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			msgID := buildHexID("msg_")

			m.state[startData.Index] = &GeminiMwState{Index: startData.Index, ItemID: msgID}

			return GeminiTextStart{Index: startData.Index, MsgID: msgID}.GeminiTo()

		//	Gemini func_call 总是以step.delta单事件完整返回arguments,但是Gemini不保证行为一定如此
		//  此非默认行为,应以增量为核心,而非默认返回全量
		case "function_call":
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			fcID := buildHexID("fc_")
			data, err := parseSSEEvent[GeminiStartFunc](startData.Step.Extra)
			if err != nil {
				return nil, false, err
			}

			data.Index = startData.Index
			data.FcID = fcID

			m.state[startData.Index] = &GeminiMwState{
				Index:  startData.Index,
				IsFunc: true,
				ItemID: fcID,
				CallID: data.CallID,
				Name:   data.Name}

			return data.GeminiTo()

		default:
			return nil, false, fmt.Errorf(
				"unknown/unrecognized type encountered by gateway. start_type: %s", startData.Step.Type)

		}

	case "step.delta":
		deltaData, err := parseSSEEvent[DeltaRoute](routeData.Extra)
		if err != nil {
			return nil, false, err
		}

		switch deltaData.Delta.Type {
		case "thought_signature", "google_search_call", "google_search_result":
			return nil, false, nil

		case "text":
			textData, err := parseSSEEvent[GeminiDeltaText](deltaData.Delta.Extra)
			if err != nil {
				return nil, false, err
			}
			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("index: %d, 增量state无记录", deltaData.Index)
			}
			if state.IsFunc {
				return nil, false, fmt.Errorf(
					"index: %d, func state 收到 text delta", deltaData.Index,
				)
			}

			textData.ItemID = state.ItemID
			textData.Index = deltaData.Index

			state.buf.WriteString(textData.Text)

			return textData.GeminiTo()

		case "arguments_delta":
			funcData, err := parseSSEEvent[GeminiDeltaFunc](deltaData.Delta.Extra)
			if err != nil {
				return nil, false, err
			}
			state, ok := m.state[deltaData.Index]
			if !ok {
				return nil, false, fmt.Errorf("index: %d, 增量state无记录", deltaData.Index)
			}
			if !state.IsFunc {
				return nil, false, fmt.Errorf("index 标记与实际承载类型不同,非func")
			}

			funcData.ItemID = state.ItemID
			funcData.Index = deltaData.Index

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
				"stop event 出现悬空Index：%d", stopIndex.Index,
			)
		}

		if !state.IsFunc {
			textData := GeminiTextStop{
				Index:  stopIndex.Index,
				ItemID: state.ItemID,
				Text:   state.buf.String(),
			}
			delete(m.state, stopIndex.Index)
			return textData.GeminiTo()
		}

		funcData := GeminiFuncStop{
			OutputIndex: stopIndex.Index,
			Item: GeminiFuncItemDone{
				ID:        state.ItemID,
				Arguments: state.buf.String(),
				CallID:    state.CallID,
				Name:      state.Name,
			},
		}

		delete(m.state, stopIndex.Index)
		return funcData.GeminiTo()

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

func NonStreamMW(resp io.ReadCloser) ([]byte, error) {
	geminiResp := GeminiNativeResponse{}

	if err := json.UnmarshalRead(resp, &geminiResp); err != nil {
		return nil, err
	}

	return json.Marshal(geminiResp)
}

func (m *GeminiMiddleware) ConvertRun(line []byte) ([]byte, bool, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return nil, false, nil
	}

	if bytes.HasPrefix(line, []byte("event:")) {
		return nil, false, nil
	}

	return m.Translate(line)
}
