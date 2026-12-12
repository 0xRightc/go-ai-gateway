package claudeconv

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/services/sse"
	"slices"
	"time"
)

type ClaudeToOpenai interface {
	ClaudeTo() ([]byte, bool, error)
}

// EventRouteData Routing SSE Events
type EventRouteData struct {
	Type string `json:"type"`
}

// ClaudeSSEError event
type ClaudeSSEError struct {
	Error struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

func (c ClaudeSSEError) MarshalJSONTo(enc *jsontext.Encoder) error {
	errData := struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
		Param   string `json:"param"`
	}{
		Type:    "error",
		Code:    c.Error.Type,
		Message: c.Error.Message,
	}

	if err := json.MarshalEncode(enc, errData); err != nil {
		return fmt.Errorf("marshal claude: %w", err)
	}
	return nil
}

func (c ClaudeSSEError) ClaudeTo() ([]byte, bool, error) {
	event, err := sse.EncodeEvent("error", c)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}
	return event, true, nil
}

func claudeError(line []byte) ([]byte, bool, error) {
	schema, err := sse.ParseSSEEvent[ClaudeSSEError](line)
	if err != nil {
		return nil, false, err
	}
	return schema.ClaudeTo()
}

// MessageStart to OpenAI created
type MessageStart struct {
	CreatedAt int64 `json:"-"`
	Message   struct {
		Model string `json:"model"`
		Id    string `json:"id"`

		Usage jsontext.Value `json:"usage"`
	} `json:"message"`
}
type MessageToCreatedEvent struct {
	ID        string `json:"id"`
	Model     string `json:"model"`
	Object    string `json:"object"`
	CreatedAt int64  `json:"created_at"`
	Status    string `json:"status"`
}

func (c MessageStart) ClaudeTo() ([]byte, bool, error) {
	schema := struct {
		Type     string                `json:"type"`
		Response MessageToCreatedEvent `json:"response"`
	}{
		Type: "response.created",
		Response: MessageToCreatedEvent{
			ID:        c.Message.Id,
			Model:     c.Message.Model,
			Object:    "response",
			CreatedAt: c.CreatedAt,
			Status:    "in_progress",
		},
	}

	createdEvent, err := sse.EncodeEvent(schema.Type, schema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	schema.Type = "response.in_progress"

	progressEvent, err := sse.EncodeEvent(schema.Type, schema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	return append(createdEvent, progressEvent...), true, nil
}

func (c *ClaudeStreamConverter) messageStart(line []byte) ([]byte, bool, error) {
	schema, err := sse.ParseSSEEvent[MessageStart](line)
	if err != nil {
		return nil, false, err
	}
	createdAt := time.Now().Unix()
	schema.CreatedAt = createdAt

	c.statefulMeta = statefulData{
		statefulID: schema.Message.Id,
		model:      schema.Message.Model,
		createdAt:  createdAt,
	}

	if err := json.Unmarshal(
		schema.Message.Usage,
		&c.statefulMeta.usage,
	); err != nil {
		return nil, false, fmt.Errorf(
			"unmarshal messageStart usage claude: %w", err,
		)
	}

	return schema.ClaudeTo()
}

// ===========================
// ContentBlockStart to OpenAI
// ===========================

type ContentStratRoute struct {
	Type string `json:"type"`
}

type ContentBlockStart struct {
	Index        int64             `json:"index"`
	ContentBlock ContentStratRoute `json:"content_block"`
}

// ContentBlockThinking to OpenAI
type ContentBlockThinking struct {
	ItemId string `json:"-"`
	Index  int64  `json:"-"`
}

type ReasoningAddedItem struct {
	Type             string `json:"type"`
	Id               string `json:"id"`
	Summary          []any  `json:"summary"`
	Content          []any  `json:"content"`
	EncryptedContent string `json:"encrypted_content,omitzero"`
}

type ToOpenaiOutputItemAdded struct {
	Type        string             `json:"type"`
	OutputIndex int64              `json:"output_index"`
	Item        ReasoningAddedItem `json:"item"`
}

type ToOpenaiSummaryPartAdded struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Part         struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"part"`
}

func (c ContentBlockThinking) ClaudeTo() ([]byte, bool, error) {
	itemAddedScheme := ToOpenaiOutputItemAdded{
		Type:        "response.output_item.added",
		OutputIndex: c.Index,
		Item: ReasoningAddedItem{
			Type:    "reasoning",
			Id:      c.ItemId,
			Summary: []any{},
			Content: []any{},
		},
	}
	itemAddedEvent, err := sse.EncodeEvent(itemAddedScheme.Type, itemAddedScheme)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	summaryPartSchema := ToOpenaiSummaryPartAdded{
		Type:         "response.reasoning_summary_part.added",
		ItemID:       c.ItemId,
		OutputIndex:  c.Index,
		SummaryIndex: 0,
	}
	summaryPartSchema.Part.Type = "summary_text"

	partEvent, err := sse.EncodeEvent(summaryPartSchema.Type, summaryPartSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	return append(itemAddedEvent, partEvent...), true, nil

}

// ContentBlockTextStart to OpenAI

//type ContentBlockTextStart struct {
//	Type    string `json:"type"`
//	Index   int64  `json:"index"`
//	Content struct {
//		Type string `json:"type"`
//		Text string `json:"text"`
//	} `json:"content"`
//}

type ContentBlockTextStart struct {
	Index  int64  `json:"-"`
	ItemId string `json:"-"`
}

type TextAddedItem struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Status  string `json:"status"`
	Content []any  `json:"content"`
	//Phase   string `json:"phase"`
	Role string `json:"role"`
}
type ToOpenaiTextAdded struct {
	Type        string        `json:"type"`
	OutputIndex int64         `json:"output_index"`
	Item        TextAddedItem `json:"item"`
}

type ContentPart struct {
	Type        string `json:"type"`
	Annotations []any  `json:"annotations"`
	Logprobs    []any  `json:"logprobs"`
	Text        string `json:"text"`
}
type ToOpenaiContentPartAdded struct {
	Type         string      `json:"type"`
	ContentIndex int64       `json:"content_index"`
	OutputIndex  int64       `json:"output_index"`
	ItemID       string      `json:"item_id"`
	Part         ContentPart `json:"part"`
}

func (c ContentBlockTextStart) ClaudeTo() ([]byte, bool, error) {
	textAddedScheme := ToOpenaiTextAdded{
		Type:        "response.output_item.added",
		OutputIndex: c.Index,
		Item: TextAddedItem{
			Type:    "message",
			ID:      c.ItemId,
			Status:  "in_progress",
			Content: []any{},
			//Phase:   "final_answer",
			Role: "assistant",
		},
	}
	textAddedEvent, err := sse.EncodeEvent(textAddedScheme.Type, textAddedScheme)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	partSchema := ToOpenaiContentPartAdded{
		Type:        "response.content_part.added",
		OutputIndex: c.Index,
		ItemID:      c.ItemId,
		Part: ContentPart{
			Type:        "output_text",
			Annotations: []any{},
			Logprobs:    []any{},
		},
	}

	partEvent, err := sse.EncodeEvent(partSchema.Type, partSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	return append(textAddedEvent, partEvent...), true, nil
}

// ContentBlockToolUse to func_call
type ContentBlockToolUse struct {
	Index  int64  `json:"-"`
	ItemId string `json:"-"`

	ContentBlock struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`

		// 无参tool 只有start 事件有一个object
		Input jsontext.Value `json:"input"`
	} `json:"content_block"`
}

type ToolItem struct {
	Type      string `json:"type"`
	Id        string `json:"id"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Status    string `json:"status"`
	Arguments string `json:"arguments"`
}

type ToOpenaiOutputItemTool struct {
	Type        string   `json:"type"`
	OutputIndex int64    `json:"output_index"`
	Item        ToolItem `json:"item"`
}

func (c ContentBlockToolUse) ClaudeTo() ([]byte, bool, error) {
	toolSchema := ToOpenaiOutputItemTool{
		Type:        "response.output_item.added",
		OutputIndex: c.Index,
		Item: ToolItem{
			Type:   "function_call",
			Id:     c.ItemId,
			CallID: c.ContentBlock.ID,
			Name:   c.ContentBlock.Name,
			Status: "in_progress",
		},
	}

	toolEvent, err := sse.EncodeEvent(toolSchema.Type, toolSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	return toolEvent, true, nil
}

// ===========================
// ContentBlockDelta to OpenAI
// ===========================

type ClaudeStateful interface {
	ClaudeToOpenai
	ApplyState(*BlockMetadata) error
}

func (c *ClaudeStreamConverter) deltaConv[T ClaudeStateful](line []byte, rawIndex int64) ([]byte, bool, error) {
	schema, err := sse.ParseSSEEvent[T](line)
	if err != nil {
		return nil, false, fmt.Errorf("deltaConv parse claude: %w", err)
	}

	state := c.BlockState[rawIndex]

	if err := schema.ApplyState(state); err != nil {
		return nil, false, err
	}
	return schema.ClaudeTo()
}

type ContentBlockDelta struct {
	Type  string `json:"type"`
	Index int64  `json:"index"`
	Delta struct {
		Type string `json:"type"`
	} `json:"delta"`
}

// ContentDeltaThinking to Openai
type ContentDeltaThinking struct {
	Index  int64  `json:"-"`
	ItemId string `json:"-"`

	Delta struct {
		Type     string `json:"type"`
		Thinking string `json:"thinking"`
	} `json:"delta"`
}

type ToOpenaiSummaryText struct {
	Type         string `json:"type"`
	ItemID       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Delta        string `json:"delta"`
}

func (c *ContentDeltaThinking) ApplyState(state *BlockMetadata) error {
	if state.blockType != BlockThinking {
		return fmt.Errorf(
			"claude_stream: thinking_delta requires block type %q, got %q",
			BlockThinking, state.blockType,
		)
	}

	c.ItemId = state.itemID
	c.Index = state.outputIndex

	state.buf.WriteString(c.Delta.Thinking)
	return nil
}

func (c *ContentDeltaThinking) ClaudeTo() ([]byte, bool, error) {
	deltaSchema := ToOpenaiSummaryText{
		Type:        "response.reasoning_summary_text.delta",
		ItemID:      c.ItemId,
		OutputIndex: c.Index,
		Delta:       c.Delta.Thinking,
	}

	deltaEvent, err := sse.EncodeEvent(deltaSchema.Type, deltaSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode claude: %w", err)
	}

	return deltaEvent, true, nil
}

// ContentDeltaText to OpenAI
type ContentDeltaText struct {
	Index  int64  `json:"-"`
	ItemId string `json:"-"`
	Delta  struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"delta"`
}

type ToOpenaiDeltaText struct {
	Type         string `json:"type"`
	ContentIndex int64  `json:"content_index"`
	Delta        string `json:"delta"`
	ItemId       string `json:"item_id"`
	Logprobs     []any  `json:"logprobs"`
	OutputIndex  int64  `json:"output_index"`
}

func (c *ContentDeltaText) ApplyState(state *BlockMetadata) error {
	if state.blockType != BlockText {
		return fmt.Errorf(
			"claude_stream: text_delta requires block type %q, got %q",
			BlockText, state.blockType,
		)
	}

	c.ItemId = state.itemID
	c.Index = state.outputIndex
	state.buf.WriteString(c.Delta.Text)
	return nil
}

func (c *ContentDeltaText) ClaudeTo() ([]byte, bool, error) {
	schema := ToOpenaiDeltaText{
		Type:        "response.output_text.delta",
		Delta:       c.Delta.Text,
		ItemId:      c.ItemId,
		Logprobs:    []any{},
		OutputIndex: c.Index,
	}
	event, err := sse.EncodeEvent(schema.Type, schema)
	if err != nil {
		return nil, false, fmt.Errorf("encode ContentDeltaText claude: %w", err)
	}
	return event, true, nil
}

// ContentDeltaTool to OpenAI
type ContentDeltaTool struct {
	Index  int64  `json:"-"`
	ItemId string `json:"-"`
	Delta  struct {
		Type        string `json:"type"`
		PartialJson string `json:"partial_json"`
	} `json:"delta"`
}

type ToOpenaiFuncCall struct {
	Type        string `json:"type"`
	Delta       string `json:"delta"`
	ItemId      string `json:"item_id"`
	OutputIndex int64  `json:"output_index"`
}

func (c *ContentDeltaTool) ApplyState(state *BlockMetadata) error {
	if state.blockType != BlockToolUse {
		return fmt.Errorf(
			"claude_stream: input_json_delta requires block type %q, got %q",
			BlockToolUse, state.blockType,
		)
	}
	c.ItemId = state.itemID
	c.Index = state.outputIndex
	state.buf.WriteString(c.Delta.PartialJson)

	return nil
}
func (c *ContentDeltaTool) ClaudeTo() ([]byte, bool, error) {
	schema := ToOpenaiFuncCall{
		Type:        "response.function_call_arguments.delta",
		Delta:       c.Delta.PartialJson,
		ItemId:      c.ItemId,
		OutputIndex: c.Index,
	}
	event, err := sse.EncodeEvent(schema.Type, schema)
	if err != nil {
		return nil, false, fmt.Errorf("encode ContentDeltaTool claude: %w", err)
	}
	return event, true, nil
}

// ContentDeltaSignature swallow
type ContentDeltaSignature struct {
	Delta struct {
		Signature string `json:"signature"`
	} `json:"delta"`
}

func (c *ContentDeltaSignature) ApplyState(state *BlockMetadata) error {
	if state.blockType != BlockThinking {
		return fmt.Errorf(
			"claude_stream: Signature requires block type %q, got %q",
			BlockThinking, state.blockType,
		)
	}
	state.signature = c.Delta.Signature
	return nil
}
func (c *ContentDeltaSignature) ClaudeTo() ([]byte, bool, error) {
	return nil, false, nil
}

// ===========================
// ContentBlockStop to OpenAI
// ===========================

// ContentBlockStop to Openai
type ContentBlockStop struct {
	Index int64 `json:"index"`
}

// ToSummaryTextDone to Openai
type ToSummaryTextDone struct {
	Type         string `json:"type"`
	ItemId       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	SummaryIndex int64  `json:"summary_index"`
	Text         string `json:"text"`
}
type SummaryPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}
type ToSummaryPartDone struct {
	Type         string      `json:"type"`
	ItemId       string      `json:"item_id"`
	OutputIndex  int64       `json:"output_index"`
	SummaryIndex int64       `json:"summary_index"`
	Part         SummaryPart `json:"part"`
}

type SummaryOutputItemDoneItem struct {
	Type             string        `json:"type"`
	ID               string        `json:"id"`
	Summary          []SummaryPart `json:"summary"`
	Content          []any         `json:"content"`
	EncryptedContent string        `json:"encrypted_content"`
}
type ToSummaryOutputItemDone struct {
	Type        string                    `json:"type"`
	OutputIndex int64                     `json:"output_index"`
	Item        SummaryOutputItemDoneItem `json:"item"`
}

func thinkingStop(state *BlockMetadata) ([]byte, bool, error) {
	text := state.buf.String()
	signature := state.signature
	if signature == "" {
		return nil, false, fmt.Errorf("claude_stream: signature is empty")
	}

	summaryTextSchema := ToSummaryTextDone{
		Type:        "response.reasoning_summary_text.done",
		ItemId:      state.itemID,
		OutputIndex: state.outputIndex,
		Text:        text,
	}

	textEvent, err := sse.EncodeEvent(summaryTextSchema.Type, summaryTextSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode thinking stop: %w", err)
	}

	partDoneSchema := ToSummaryPartDone{
		Type:        "response.reasoning_summary_part.done",
		ItemId:      state.itemID,
		OutputIndex: state.outputIndex,
		Part: SummaryPart{
			Type: "summary_text",
			Text: text,
		},
	}
	partEvent, err := sse.EncodeEvent(partDoneSchema.Type, partDoneSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode thinking stop: %w", err)
	}

	itemDone := ToSummaryOutputItemDone{
		Type:        "response.output_item.done",
		OutputIndex: state.outputIndex,
		Item: SummaryOutputItemDoneItem{
			Type: "reasoning",
			ID:   state.itemID,
			Summary: []SummaryPart{
				{
					Type: "summary_text",
					Text: text,
				},
			},
			Content:          []any{},
			EncryptedContent: signature,
		},
	}
	itemDoneEvent, err := sse.EncodeEvent(itemDone.Type, itemDone)
	if err != nil {
		return nil, false, fmt.Errorf("encode thinking stop: %w", err)
	}

	return slices.Concat(textEvent, partEvent, itemDoneEvent), true, nil
}

// ToOpenaiTextDone to Openai
type ToOpenaiTextDone struct {
	Type         string `json:"type"`
	ItemId       string `json:"item_id"`
	OutputIndex  int64  `json:"output_index"`
	ContentIndex int64  `json:"content_index"`
	Text         string `json:"text"`
	Logprobs     []any  `json:"logprobs"`
}

type PartTextItem struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Annotations []any  `json:"annotations"`
	Logprobs    []any  `json:"logprobs"`
}
type ToOpenaiTextPartDone struct {
	Type         string       `json:"type"`
	ItemId       string       `json:"item_id"`
	OutputIndex  int64        `json:"output_index"`
	ContentIndex int64        `json:"content_index"`
	Part         PartTextItem `json:"part"`
}

type OpenaiOutputDoneItem struct {
	Type    string         `json:"type"`
	ID      string         `json:"id"`
	Role    string         `json:"role"`
	Status  string         `json:"status"`
	Content []PartTextItem `json:"content"`
}

type ToOpenaiTextOutputItem struct {
	Type        string               `json:"type"`
	OutputIndex int64                `json:"output_index"`
	Item        OpenaiOutputDoneItem `json:"item"`
}

func textStop(state *BlockMetadata) ([]byte, bool, error) {
	text := state.buf.String()

	textSchema := ToOpenaiTextDone{
		Type:        "response.output_text.done",
		ItemId:      state.itemID,
		OutputIndex: state.outputIndex,
		Text:        text,
		Logprobs:    []any{},
	}
	textEvent, err := sse.EncodeEvent(textSchema.Type, textSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode text stop: %w", err)
	}

	part := PartTextItem{
		Type:        "output_text",
		Text:        text,
		Annotations: []any{},
		Logprobs:    []any{},
	}

	partDoneSchema := ToOpenaiTextPartDone{
		Type:        "response.content_part.done",
		ItemId:      state.itemID,
		OutputIndex: state.outputIndex,
		Part:        part,
	}
	partEvent, err := sse.EncodeEvent(partDoneSchema.Type, partDoneSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode text stop: %w", err)
	}

	outputItemDone := ToOpenaiTextOutputItem{
		Type:        "response.output_item.done",
		OutputIndex: state.outputIndex,
		Item: OpenaiOutputDoneItem{
			Type:   "message",
			ID:     state.itemID,
			Role:   "assistant",
			Status: "completed",
			Content: []PartTextItem{
				part,
			},
		},
	}

	outputItemEvent, err := sse.EncodeEvent(outputItemDone.Type, outputItemDone)
	if err != nil {
		return nil, false, fmt.Errorf("encode text stop: %w", err)
	}

	return slices.Concat(textEvent, partEvent, outputItemEvent), true, nil
}

// ToOpenaiFuncCallArgsDone to Openai
type ToOpenaiFuncCallArgsDone struct {
	Type        string `json:"type"`
	ItemId      string `json:"item_id"`
	OutputIndex int64  `json:"output_index"`
	Arguments   string `json:"arguments"`
}

type OutputItemDone struct {
	Type      string `json:"type"`
	ID        string `json:"id"`
	Status    string `json:"status"`
	Arguments string `json:"arguments"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
}

type ToOpenaiFuncOutputItemDone struct {
	Type        string         `json:"type"`
	OutputIndex int64          `json:"output_index"`
	Item        OutputItemDone `json:"item"`
}

func toolStop(state *BlockMetadata) ([]byte, bool, error) {
	args := state.buf.String()
	if len(args) == 0 {
		args = string(state.initialArgs)
	}

	value := jsontext.Value(args)
	if !value.IsValid() || value.Kind() != '{' {
		return nil, false, fmt.Errorf(
			"claude_stream: invalid tool stop arguments",
		)
	}

	if state.callID == "" || state.Name == "" {
		return nil, false, fmt.Errorf("claude_stream: invalid tool stop call ID or Name")
	}

	argsDoneSchema := ToOpenaiFuncCallArgsDone{
		Type:        "response.function_call_arguments.done",
		Arguments:   args,
		ItemId:      state.itemID,
		OutputIndex: state.outputIndex,
	}
	argsDoneEvent, err := sse.EncodeEvent(argsDoneSchema.Type, argsDoneSchema)
	if err != nil {
		return nil, false, fmt.Errorf("encode tool stop: %w", err)
	}

	outputItemDone := ToOpenaiFuncOutputItemDone{
		Type:        "response.output_item.done",
		OutputIndex: state.outputIndex,
		Item: OutputItemDone{
			Type:      "function_call",
			ID:        state.itemID,
			Status:    "completed",
			Arguments: args,
			CallID:    state.callID,
			Name:      state.Name,
		},
	}

	outputItemEvent, err := sse.EncodeEvent(outputItemDone.Type, outputItemDone)
	if err != nil {
		return nil, false, fmt.Errorf("encode tool stop: %w", err)
	}
	return slices.Concat(argsDoneEvent, outputItemEvent), true, nil
}

// ===========================
// MessageDelta to OpenaiCompleted
// ===========================

type MessageDelta struct {
	Delta struct {
		StopReason StopReasonToStatus `json:"stop_reason"`
	} `json:"delta"`
	Usage jsontext.Value `json:"usage"`
}

// ToOpenaiCompleted.ClaudeUsage 流式与非流式响应共用 ClaudeUsage，
// 通过 MarshalJSONTo 统一完成 Usage 到 OpenAI Responses 协议的映射。

type ToOpenaiCompleted struct {
	ID                string         `json:"id"`
	Model             string         `json:"model"`
	Object            string         `json:"object"`
	CreatedAt         int64          `json:"created_at"`
	Status            string         `json:"status"`
	IncompleteDetails jsontext.Value `json:"incomplete_details"`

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
	Usage  ClaudeUsage                `json:"usage"`
}

func (c *ClaudeStreamConverter) buildCompletedEvent(line []byte) ([]byte, bool, error) {
	schema, err := sse.ParseSSEEvent[MessageDelta](line)
	if err != nil {
		return nil, false, fmt.Errorf("parse BuildCompletedEvent: %w", err)
	}

	status, incomplete, err := schema.Delta.StopReason.ToResponsesStatus()
	if err != nil {
		return nil, false, fmt.Errorf("claude_stream: stop reason conversion failed: %w", err)
	}

	completedType := "response." + status

	if err := json.Unmarshal(
		schema.Usage,
		&c.statefulMeta.usage,
	); err != nil {
		return nil, false, fmt.Errorf(
			"claude_stream: usage conversion failed: %w", err,
		)
	}

	response := ToOpenaiCompleted{
		ID:                c.statefulMeta.statefulID,
		Model:             c.statefulMeta.model,
		Object:            "response",
		CreatedAt:         c.statefulMeta.createdAt,
		Status:            status,
		IncompleteDetails: incomplete,
		Usage:             c.statefulMeta.usage,
	}

	completed := struct {
		Type     string            `json:"type"`
		Response ToOpenaiCompleted `json:"response"`
	}{
		Type:     completedType,
		Response: response,
	}

	event, err := sse.EncodeEvent(completed.Type, completed)
	if err != nil {
		return nil, false, fmt.Errorf("encode BuildCompletedEvent: %w", err)
	}

	c.CompletedEvent = event

	return nil, false, nil
}
