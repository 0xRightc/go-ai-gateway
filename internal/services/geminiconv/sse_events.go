package geminiconv

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"slices"
	"time"
)

/*
不同 Provider 的原生协议在字段结构、事件粒度及语义表达上存在差异，
因此无法保证协议之间的完全等价转换。

Gateway 以语义对齐为目标，尽可能保留原始协议的信息与行为。

对于目标协议要求、但源协议缺失且无法唯一推导的字段，
Gateway 可进行必要的兼容性补全，但不保证其与原生字段具有完全相同的语义。

对于补全或重构的非等价字段，Gateway 负责在后续请求中进行识别与还原，
避免将兼容性字段直接作为原生协议字段透传。

该转换机制不承诺协议能力的完全无损映射。
*/

func buildNewLine(event []byte, dataLine []byte) []byte {
	return slices.Concat(event, []byte("data: "), dataLine, []byte("\n\n"))
}

type GeminiToResponses interface {
	GeminiTo() ([]byte, bool, error)
}

func ConverterGeminiEvent[T GeminiToResponses](line []byte) ([]byte, bool, error) {
	data, err := sse.ParseSSEEvent[T](line)
	if err != nil {
		return nil, false, err
	}

	return data.GeminiTo()
}

type ErrorGemini struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type ErrorToOpenAI struct {
	Type    string  `json:"type"`
	Code    string  `json:"code"`
	Message string  `json:"message"`
	Params  *string `json:"params"`
}

func (g ErrorGemini) GeminiTo() ([]byte, bool, error) {
	errData, err := json.Marshal(ErrorToOpenAI{
		Type:    "error",
		Code:    g.Error.Code,
		Message: g.Error.Message,
	})
	if err != nil {
		return nil, false, err
	}
	event := []byte("event: error\n")
	return buildNewLine(event, errData), true, nil
}

//func ConverterError(line []byte) ([]byte, bool, error) {
//	errData, err := parseSSEEvent[ErrorGemini](line)
//	if err != nil {
//		return nil, false, fmt.Errorf(
//			"GeminiStreamConverter  route 'error' Unmarshal err: %w, rawLine: %s", err, string(line))
//	}
//
//	return nil, false, fmt.Errorf(
//		"GeminiSSE error_message: %s, error_code: %s", errData.Error.Message, errData.Error.Code)
//}

type GeminiCreated struct {
	Interaction struct {
		Id     string `json:"id"`
		Status string `json:"status"`
		Object string `json:"object"`
		Model  string `json:"model"`
	} `json:"interaction"`
	EventType string `json:"event_type"`
}

type ResponseItem struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created_at"`
	Status  string `json:"status"`
	Model   string `json:"model"`
}

func (g GeminiCreated) GeminiTo() ([]byte, bool, error) {
	nowTime := time.Now().Unix()

	newData := struct {
		Type     string       `json:"type"`
		Response ResponseItem `json:"response"`
	}{
		Type: "response.created",
		Response: ResponseItem{
			ID:      g.Interaction.Id,
			Object:  "response",
			Created: nowTime,
			Status:  g.Interaction.Status,
			Model:   g.Interaction.Model,
		},
	}

	dataLine, err := json.Marshal(newData)
	if err != nil {
		return nil, false, err
	}

	event := []byte("event: response.created\n")
	return buildNewLine(event, dataLine), true, nil
}

type GeminiUpdated struct {
	InteractionId string `json:"interaction_id"`
	Status        string `json:"status"`
}

func (g GeminiUpdated) GeminiTo() ([]byte, bool, error) {
	nowTime := time.Now().Unix()
	newData := struct {
		Type     string       `json:"type"`
		Response ResponseItem `json:"response"`
	}{
		Type: "response.in_progress",
		Response: ResponseItem{
			ID:      g.InteractionId,
			Object:  "response",
			Created: nowTime,
			Status:  g.Status,
		},
	}

	dataLine, err := json.Marshal(newData)
	if err != nil {
		return nil, false, err
	}

	event := []byte("event: response.in_progress\n")

	return buildNewLine(event, dataLine), true, nil
}

type GeminiThought struct {
	Index int64
	RsID  string
}

type ReasoningItem struct {
	Type             string `json:"type"`
	ID               string `json:"id"`
	Summary          []any  `json:"summary"`
	Content          []any  `json:"content"`
	EncryptedContent string `json:"encrypted_content,omitempty"`
}

type GeminiThoughtToResponse struct {
	Type        string        `json:"type"`
	OutputIndex int64         `json:"output_index"`
	Item        ReasoningItem `json:"item"`
}

type SummaryPart struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Part         struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"part"`
}

func (g GeminiThought) GeminiTo() ([]byte, bool, error) {
	event := []byte("event: response.output_item.added\n")
	schema := GeminiThoughtToResponse{
		Type:        "response.output_item.added",
		OutputIndex: g.Index,
		Item: ReasoningItem{
			Type:    "reasoning",
			ID:      g.RsID,
			Summary: []any{},
			Content: []any{},
		},
	}
	dataLine, err := json.Marshal(schema)
	if err != nil {
		return nil, false, err
	}

	summaryPart := []byte("event: response.reasoning_summary_part.added\n")
	summarySchema := SummaryPart{
		Type:         "response.reasoning_summary_part.added",
		ItemID:       g.RsID,
		OutputIndex:  g.Index,
		SummaryIndex: 0,
	}
	summarySchema.Part.Type = "summary_text"

	summaryBytes, err := json.Marshal(summarySchema)
	if err != nil {
		return nil, false, err
	}

	addedLine := buildNewLine(event, dataLine)
	summaryLine := buildNewLine(summaryPart, summaryBytes)

	return append(addedLine, summaryLine...), true, nil
}

type GeminiTextStart struct {
	Index int64
	MsgID string
}

type GeminiTextItem struct {
	Id      string `json:"id"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Content []any  `json:"content"`
	Phase   string `json:"phase"`
	Role    string `json:"role"`
}

type GeminiTextPart struct {
	Type         string `json:"type"`
	ContentIndex int64  `json:"content_index"`
	ItemId       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	Part         struct {
		Type        string `json:"type"`
		Annotations []any  `json:"annotations"`
		Logprobs    []any  `json:"logprobs"`
		Text        string `json:"text"`
	} `json:"part"`
}

func (g GeminiTextStart) GeminiTo() ([]byte, bool, error) {
	startLine, err := json.Marshal(struct {
		Type        string         `json:"type"`
		OutputIndex int64          `json:"output_index"`
		Item        GeminiTextItem `json:"item"`
	}{
		Type:        "response.output_item.added",
		OutputIndex: g.Index,
		Item: GeminiTextItem{
			Id:      g.MsgID,
			Type:    "message",
			Status:  "in_progress",
			Content: []any{},
			Phase:   "final_answer",
			Role:    "assistant",
		},

		//	sequence_number 无法复现,全局计数非核心字段,强行复现无难度,但实际价值远低于风险
	})

	if err != nil {
		return nil, false, err
	}

	part := GeminiTextPart{
		Type:        "response.content_part.added",
		ItemId:      g.MsgID,
		OutputIndex: g.Index,
	}

	part.Part.Type = "output_text"
	part.Part.Annotations = []any{}
	part.Part.Logprobs = []any{}

	partLine, err := json.Marshal(part)
	if err != nil {
		return nil, false, err
	}

	startEvent := []byte("event: response.output_item.added\n")
	startResult := buildNewLine(startEvent, startLine)

	partEvent := []byte("event: response.content_part.added\n")
	partResult := buildNewLine(partEvent, partLine)

	return append(startResult, partResult...), true, nil

}

type GeminiStartFunc struct {
	Index int64  `json:"-"`
	FcID  string `json:"-"`

	CallID    string         `json:"id"`
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}

type GeminiFuncItem struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
	// Gemini SSE 事件start为{}对象,OpenAI为""
	// Gemini Delta 为String类型
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
}

func (g GeminiStartFunc) GeminiTo() ([]byte, bool, error) {
	funcData, err := json.Marshal(struct {
		Type        string         `json:"type"`
		Item        GeminiFuncItem `json:"item"`
		OutputIndex int64          `json:"output_index"`
	}{
		Type:        "response.output_item.added",
		OutputIndex: g.Index,
		Item: GeminiFuncItem{
			ID:     g.FcID,
			Type:   "function_call",
			Status: "in_progress",
			CallID: g.CallID,
			Name:   g.Name,
		},
	})
	if err != nil {
		return nil, false, err
	}

	event := []byte("event: response.output_item.added\n")
	funcLine := buildNewLine(event, funcData)
	return funcLine, true, nil
}

type SummaryDelta struct {
	Content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Type string `json:"type"`
}

type GeminiSummaryDelta struct {
	Index  int64        `json:"index"`
	Delta  SummaryDelta `json:"delta"`
	ItemID string       `json:"-"`
}

type SummaryToResponses struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Delta        string `json:"delta"`
}

func (g GeminiSummaryDelta) GeminiTo() ([]byte, bool, error) {
	event := []byte("event: response.reasoning_summary_text.delta\n")
	schema := SummaryToResponses{
		Type:         "response.reasoning_summary_text.delta",
		ItemID:       g.ItemID,
		OutputIndex:  g.Index,
		SummaryIndex: 0,
		Delta:        g.Delta.Content.Text,
	}

	schemaBytes, err := json.Marshal(schema)
	if err != nil {
		return nil, false, err
	}

	return buildNewLine(event, schemaBytes), true, nil
}

type GeminiThoughtSignature struct {
	Index int64 `json:"index"`
	Delta struct {
		Type      string `json:"type"`
		Signature string `json:"signature"`
	} `json:"delta"`
}

func (g GeminiThoughtSignature) GeminiTo() ([]byte, bool, error) {
	return nil, false, nil
}

type GeminiDeltaText struct {
	ItemID string `json:"-"`
	Index  int64  `json:"-"`
	Text   string `json:"text"`
}

type ToOpenaiTextDelta struct {
	Type         string `json:"type"`
	ContentIndex int64  `json:"content_index"`
	Delta        string `json:"delta"`
	ItemId       string `json:"item_id"`
	Logprobs     []any  `json:"logprobs"`
	OutputIndex  int64  `json:"output_index"`
}

func (g GeminiDeltaText) GeminiTo() ([]byte, bool, error) {
	textLine, err := json.Marshal(ToOpenaiTextDelta{
		Type:        "response.output_text.delta",
		Delta:       g.Text,
		ItemId:      g.ItemID,
		Logprobs:    []any{},
		OutputIndex: g.Index,
	})

	if err != nil {
		return nil, false, err
	}
	event := []byte("event: response.output_text.delta\n")
	return buildNewLine(event, textLine), true, nil
}

type GeminiDeltaFunc struct {
	Index     int64  `json:"-"`
	ItemID    string `json:"-"`
	Arguments string `json:"arguments"`
}

type ToOpenaiFuncDelta struct {
	Type        string `json:"type"`
	Delta       string `json:"delta"`
	ItemId      string `json:"item_id"`
	OutputIndex int64  `json:"output_index"`
}

func (g GeminiDeltaFunc) GeminiTo() ([]byte, bool, error) {
	funcLine, err := json.Marshal(ToOpenaiFuncDelta{
		Type:        "response.function_call_arguments.delta",
		Delta:       g.Arguments,
		ItemId:      g.ItemID,
		OutputIndex: g.Index,
	})
	if err != nil {
		return nil, false, err
	}

	event := []byte("event: response.function_call_arguments.delta\n")
	return buildNewLine(event, funcLine), true, nil
}

// ===========================

type GeminiSummaryStop struct {
	Index     int64
	Delta     string
	ItemID    string
	SignaTrue string
}

type SummaryStopToPart struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Part         struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"part"`
}

type SummaryReasoningDone struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Text         string `json:"text"`
}

type SummaryStopToDoneItem struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Summary []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"summary"`
	Content          []any  `json:"content"`
	EncryptedContent string `json:"encrypted_content"`
}

type SummaryStopToDone struct {
	Type        string                `json:"type"`
	OutputIndex int64                 `json:"output_index"`
	Item        SummaryStopToDoneItem `json:"item"`
}

func (g GeminiSummaryStop) GeminiTo() ([]byte, bool, error) {
	partEvent := []byte("event: response.reasoning_summary_part.done\n")
	partSchema := SummaryStopToPart{
		Type:         "response.reasoning_summary_part.done",
		ItemID:       g.ItemID,
		OutputIndex:  g.Index,
		SummaryIndex: 0,
	}
	partSchema.Part.Type = "summary_text"
	partSchema.Part.Text = g.Delta
	partBytes, err := json.Marshal(partSchema)
	if err != nil {
		return nil, false, err
	}

	reasoningEvent := []byte("event: response.reasoning_summary_text.done\n")
	reasoningSchema := SummaryReasoningDone{
		Type:         "response.reasoning_summary_text.done",
		ItemID:       g.ItemID,
		OutputIndex:  g.Index,
		SummaryIndex: 0,
		Text:         g.Delta,
	}
	reasoningSchemaBytes, err := json.Marshal(reasoningSchema)
	if err != nil {
		return nil, false, err
	}

	doneEvent := []byte("event: response.output_item.done\n")
	doneSchema := SummaryStopToDone{
		Type:        "response.output_item.done",
		OutputIndex: g.Index,
		Item: SummaryStopToDoneItem{
			Type:             "reasoning",
			ID:               g.ItemID,
			Content:          []any{},
			EncryptedContent: g.SignaTrue,
		},
	}
	doneSchema.Item.Summary = []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{
		{
			Type: "summary_text",
			Text: g.Delta,
		},
	}
	doneBytes, err := json.Marshal(doneSchema)
	if err != nil {
		return nil, false, err
	}
	partLine := buildNewLine(partEvent, partBytes)
	reasoningLine := buildNewLine(reasoningEvent, reasoningSchemaBytes)
	doneLine := buildNewLine(doneEvent, doneBytes)

	return slices.Concat(partLine, reasoningLine, doneLine), true, nil
}

// ===========================

type GeminiDoneText struct {
	Type         string `json:"type"`
	ContentIndex int64  `json:"content_index"`
	ItemId       string `json:"item_id"`
	Logprobs     []any  `json:"logprobs"`
	OutputIndex  int64  `json:"output_index"`

	// Text字段若要补发,就从增量严格补发,不要给空值,
	// 部分前端(OpenWebui) (视所使用前端而定)
	// 会从Done事件直接提取Text 并覆盖增量记录,导致前端幽灵显式
	Text string `json:"text"`
}

type SnapItem struct {
	ID      string        `json:"id"`
	Type    string        `json:"type"`
	Status  string        `json:"status"`
	Content []SnapContent `json:"content"`
	Phase   string        `json:"phase"`
	Role    string        `json:"role"`
}

type SnapContent struct {
	Type        string `json:"type"`
	Annotations []any  `json:"annotations"`
	Logprobs    []any  `json:"logprobs"`
	Text        string `json:"text"`
}

type GeminiTextItemDone struct {
	Type        string   `json:"type"`
	Item        SnapItem `json:"item"`
	OutputIndex int64    `json:"output_index"`
}

type GeminiTextStop struct {
	Index  int64
	ItemID string
	Text   string
}

func (g GeminiTextStop) GeminiTo() ([]byte, bool, error) {
	textData, err := json.Marshal(GeminiDoneText{
		Type:        "response.output_text.done",
		ItemId:      g.ItemID,
		Logprobs:    []any{},
		Text:        g.Text,
		OutputIndex: g.Index,
	})
	if err != nil {
		return nil, false, err
	}
	textEvent := []byte("event: response.output_text.done\n")
	textLine := buildNewLine(textEvent, textData)

	partDone := GeminiTextPart{
		Type:        "response.content_part.done",
		ItemId:      g.ItemID,
		OutputIndex: g.Index,
	}
	partDone.Part.Type = "output_text"
	partDone.Part.Text = g.Text
	partDone.Part.Annotations = []any{}
	partDone.Part.Logprobs = []any{}

	partData, err := json.Marshal(partDone)
	if err != nil {
		return nil, false, err
	}

	partEvent := []byte("event: response.content_part.done\n")
	partLine := buildNewLine(partEvent, partData)

	itemData, err := json.Marshal(GeminiTextItemDone{
		Type:        "response.output_item.done",
		OutputIndex: g.Index,
		Item: SnapItem{
			ID:     g.ItemID,
			Type:   "message",
			Status: "completed",
			Phase:  "final_answer",
			Role:   "assistant",
			Content: []SnapContent{
				{
					Type:        "output_text",
					Annotations: []any{},
					Logprobs:    []any{},
					Text:        g.Text,
				},
			},
		},
	})

	if err != nil {
		return nil, false, err
	}

	itemEvent := []byte("event: response.output_item.done\n")
	itemLine := buildNewLine(itemEvent, itemData)

	return slices.Concat(textLine, partLine, itemLine), true, nil
}

type GeminiFuncArgumentsDone struct {
	Type        string `json:"type"`
	Arguments   string `json:"arguments"`
	ItemID      string `json:"item_id"`
	OutputIndex int64  `json:"output_index"`
}

type GeminiFuncItemDone struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Status    string `json:"status"`
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
}

type GeminiFuncStop struct {
	Type        string             `json:"type"`
	Item        GeminiFuncItemDone `json:"item"`
	OutputIndex int64              `json:"output_index"`
}

func (g GeminiFuncStop) GeminiTo() ([]byte, bool, error) {
	g.Item.Type = "function_call"
	g.Item.Status = "completed"

	g.Type = "response.output_item.done"

	doneData, err := json.Marshal(g)
	if err != nil {
		return nil, false, err
	}

	itemDoneEvent := []byte("event: response.output_item.done\n")
	itemDoneLine := buildNewLine(itemDoneEvent, doneData)

	argsDoneData, err := json.Marshal(GeminiFuncArgumentsDone{
		Type:        "response.function_call_arguments.done",
		Arguments:   g.Item.Arguments,
		ItemID:      g.Item.ID,
		OutputIndex: g.OutputIndex,
	})
	if err != nil {
		return nil, false, err
	}
	argsDoneEvent := []byte("event: response.function_call_arguments.done\n")
	argsDoneLine := buildNewLine(argsDoneEvent, argsDoneData)

	return append(argsDoneLine, itemDoneLine...), true, nil
}

type GeminiInteraction struct {
	ID      string      `json:"id"`
	Usage   GeminiUsage `json:"usage"`
	Model   string      `json:"model"`
	Created int64       `json:"created_at"`

	// TODO: Responses 最终 Output 快照的完整性及 SDK 兼容性处理。
	//
	// 当前不聚合完整 Output，利用 JSON v2 默认行为将 nil slice
	// 序列化为 []，避免客户端因字段缺失而发生异常。
	//
	// LibreChat 实测（2026-12-13）：
	//   - output: []      正常，文本及工具调用均可完整消费。
	//   - output 缺失     报错：Cannot read properties of undefined (reading 'map')。
	//   - output: null    尚未测试。
	//
	// 新版 OpenAI SDK 可能存在以下处理策略（待版本确认及回归验证）：
	//   - 缺失或 null：根据此前的流式事件重建 Output。
	//   - 非 null 数组（包括 []）：作为最终 Output 快照处理。
	//
	// SDK 的最终快照处理与客户端 UI 渲染属于不同层级，
	// 需警惕最终快照覆盖已聚合内容，导致文本或工具调用丢失。
	//
	// 若未来出现兼容性问题，可考虑以下两种方案：
	//   1. 省略 Output 或传递 null，交由支持该机制的 SDK 重建。
	//   2. Gateway 收集 response.output_item.done 中的完整 Item，
	//      按 output_index 排列并构建最终 Output 快照。
	//
	// 当前保持空数组策略，不提前引入额外的状态聚合成本。
	//
	// 历史兼容性问题：
	// 此前 OpenWebUI 曾出现流式文本正常显示，但在接收后续 Done
	// 事件后，已显示内容被空文本覆盖的“幽灵 UI”现象。
	//
	// 该问题发生于 OpenWebUI 自身实现的协议消费及状态更新逻辑，
	// 而非 OpenAI SDK 的 Output 重建机制。
	//
	// 两者本质上属于同一类问题：增量数据与最终快照不一致，
	// 消费端可能将最终快照视为权威数据，覆盖此前已聚合的内容。
	//
	// 因此需同时关注 SDK 的响应重建机制与客户端自身的状态更新策略，
	// 不应将某个客户端的兼容行为视为协议层面的通用保证。
	Output []schemas.OpenaiOutputItem `json:"output"`
}

// 流式与非流式响应共用 GeminiUsage，
// 通过 MarshalJSONTo 统一完成 Usage 到 OpenAI Responses 协议的映射。

type GeminiComplete struct {
	Interaction GeminiInteraction `json:"interaction"`
	EventType   string            `json:"event_type"`
}

func (g GeminiComplete) MarshalJSONTo(enc *jsontext.Encoder) error {
	var response struct {
		Type     string            `json:"type"`
		Response GeminiInteraction `json:"response"`
	}

	response.Type = "response.completed"
	response.Response = g.Interaction
	response.Response.Created = time.Now().Unix()

	return json.MarshalEncode(enc, response)

}

func (g GeminiComplete) GeminiTo() ([]byte, bool, error) {
	completedData, err := json.Marshal(g)
	if err != nil {
		return nil, false, err
	}
	event := []byte("event: response.completed\n")
	return buildNewLine(event, completedData), true, nil
}
