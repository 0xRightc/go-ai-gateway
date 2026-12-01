package geminiConverter

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/services/sse"
	"io"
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

type GeminiMiddleware struct {
	state          map[int64]*GeminiMwState
	allowLoss      map[int64]struct{}
	CompletedEvent []byte

	NextOutPutIndex int64
}

func NewGeminiMiddleware() *GeminiMiddleware {
	return &GeminiMiddleware{
		state:     make(map[int64]*GeminiMwState),
		allowLoss: make(map[int64]struct{}),
	}
}

func (m *GeminiMiddleware) allocateOutputIndex() int64 {
	index := m.NextOutPutIndex
	m.NextOutPutIndex++
	return index
}

func (m *GeminiMiddleware) Translate(line []byte) ([]byte, bool, error) {
	if len(m.CompletedEvent) != 0 {
		after, ok := bytes.CutPrefix(line, []byte("data:"))
		if !ok {
			return nil, false, fmt.Errorf("no data")
		}

		if bytes.Equal(bytes.TrimSpace(after), []byte("[DONE]")) {
			return m.CompletedEvent, true, nil
		}

		return nil, false, fmt.Errorf("SSE事件混乱,Completed后出现非Done事件, %s", string(after))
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
				Gemini Interactions SSE Function Call 参数传输机制：

				1. step.start
				   arguments 为 JSON Object，实测初始值为 {}。

				2. step.delta / arguments_delta
				   arguments 为 JSON String，承载参数 JSON 的文本片段。
				   客户端需要自行收集增量并重建完整参数。
				   不保证单次 delta 包含完整的 JSON 对象。

				3. step.stop
				   不提供完整的 arguments 快照，依赖客户端自行恢复参数。

				特殊边界：
				无参工具调用可能仅产生 step.start 和 step.stop，
				期间不发送任何 arguments_delta 事件。
				若仅依赖增量 Buffer，最终将得到空字符串，而非合法的空 JSON 对象 {}。

				因此必须分别保留初始参数对象与增量参数文本：
				- 存在有效增量时，使用增量组装后的参数。
				- 不存在增量时，使用 step.start 提供的初始参数。

				禁止直接将初始对象与增量文本拼接，否则将产生非法 JSON。

				该差异属于 Gemini 原生协议行为，应在 Converter 层完成归一化，
				不得将 Provider 特有的参数处理逻辑泄漏至公共 ToolCollector 或 ToolCore。

			    经 Gemini 官方 API 实测，无参 Function Call 在 step.start 中
			    返回 arguments: {}，随后直接进入 step.stop，不产生 arguments_delta。

			    因此不能将参数增量事件视为必然存在。
			    初始参数与增量参数必须独立保存，在 step.stop 阶段完成最终参数归一化。

				（Why, Gemini? Why?）
		*/
		startData, err := sse.ParseSSEEvent[StartRoute](routeData.Extra)
		if err != nil {
			return nil, false, err
		}

		switch startData.Step.Type {
		// thinking block 在未找到不依赖openWebui且找到合适得存储方案时,暂不处理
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
			// 所有Provider 理论上不可能发生重复Index的情况
			if _, exists := m.state[startData.Index]; exists {
				return nil, false, fmt.Errorf(
					"duplicate step index: %d", startData.Index)
			}

			nextIndex := m.allocateOutputIndex()

			msgID := buildHexID("msg_")

			m.state[startData.Index] = &GeminiMwState{nextOutputIndex: nextIndex, ItemID: msgID, EventType: ItemText}

			return GeminiTextStart{Index: nextIndex, MsgID: msgID}.GeminiTo()

		//	Gemini func_call 总是以step.delta单事件完整返回arguments,但是Gemini不保证行为一定如此
		//  此非默认行为,应以增量为核心,而非默认返回全量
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
				return nil, false, fmt.Errorf("index: %d, 增量state无记录", deltaData.Index)
			}
			if state.EventType != ItemText {
				return nil, false, fmt.Errorf(
					"index: %d, func state 收到 text delta", deltaData.Index,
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
				return nil, false, fmt.Errorf("index: %d, 增量state无记录", deltaData.Index)
			}
			if state.EventType != ItemFunc {
				return nil, false, fmt.Errorf("index 标记与实际承载类型不同,非func")
			}

			funcData.ItemID = state.ItemID
			funcData.Index = deltaData.Index
			funcData.Index = state.nextOutputIndex

			state.buf.WriteString(funcData.Arguments)

			return funcData.GeminiTo()

		default:
			fmt.Println(string(line))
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

func NonStreamMW(resp io.ReadCloser) ([]byte, error) {
	geminiResp := GeminiNativeResponse{}

	if err := json.UnmarshalRead(resp, &geminiResp); err != nil {
		return nil, err
	}

	return json.Marshal(geminiResp)
}

func (m *GeminiMiddleware) ConvertRun(line []byte) ([]byte, bool, error) {
	if !bytes.HasPrefix(line, []byte("data:")) {
		return nil, false, nil
	}

	return m.Translate(line)
}
