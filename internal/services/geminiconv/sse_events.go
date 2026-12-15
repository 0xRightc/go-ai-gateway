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
Upstream providers differ in field structure, event granularity, and semantics,
so exact 1:1 protocol equivalence cannot be guaranteed.

The gateway targets semantic alignment, preserving original information and
behavior as faithfully as possible. When a field required by the target protocol
is absent from the source protocol and cannot be uniquely derived, the gateway
fills in compatibility values without guaranteeing identical native semantics.

Any synthesized or reconstructed compatibility fields must be recognized and
restored by the gateway on follow-up requests rather than forwarded as native
fields. This conversion layer does not promise lossless mapping for every feature.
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

		// sequence_number is omitted; it is non-essential and maintaining a synthetic global counter adds risk with little value.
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
	// Gemini SSE start events carry {} as arguments, whereas OpenAI uses "";
	// Gemini delta events carry arguments as string chunks.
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

	// Populate Text from accumulated deltas rather than leaving it empty;
	// some frontends (such as OpenWebUI) overwrite streamed content with the done
	// event's Text field, causing a "ghost UI" reset if empty.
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

	// TODO: Final Responses output snapshot completeness and SDK compatibility.
	//
	// We currently do not aggregate the full output array and rely on JSON v2's
	// default behavior to serialize a nil slice as [], avoiding client crashes
	// caused by a missing `output` field.
	//
	// LibreChat test results (2026-12-13):
	//   - output: []      works; both text and tool calls are consumed properly.
	//   - output omitted  error: Cannot read properties of undefined (reading 'map').
	//   - output: null    not yet tested.
	//
	// Newer OpenAI SDK versions may behave as follows (pending version verification):
	//   - omitted or null: reconstruct Output from preceding streaming events.
	//   - non-null array (including []): treat as the authoritative final snapshot.
	//
	// SDK snapshot reconstruction and client UI rendering operate at different layers;
	// watch out for final snapshots overwriting already-accumulated text or tool calls.
	//
	// If compatibility issues arise in the future, consider two options:
	//   1. Omit Output or send null so compatible SDKs reconstruct it.
	//   2. Collect completed items from response.output_item.done ordered by
	//      output_index to build a full final Output snapshot.
	//
	// Keep the empty-array strategy for now to avoid premature state aggregation overhead.
	//
	// Historical compatibility note:
	// OpenWebUI previously exhibited a "ghost UI" bug where streamed text rendered
	// normally but was overwritten with empty text upon receiving a subsequent done event.
	// That issue stemmed from OpenWebUI's own state update logic rather than the OpenAI
	// SDK's Output reconstruction, though both share the same root cause: mismatches
	// between incremental deltas and final snapshots when consumers treat the final
	// snapshot as authoritative.
	//
	// Monitor both SDK reconstruction and client state update policies; do not assume
	// a single client's behavior represents a universal protocol guarantee.
	Output []schemas.OpenaiOutputItem `json:"output"`
}

// GeminiUsage is shared across streaming and non-streaming responses,
// mapping usage to the OpenAI Responses format via MarshalJSONTo.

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
