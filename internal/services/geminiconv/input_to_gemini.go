package geminiconv

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"log/slog"
	"strings"
)

/*
Package geminiconv converts OpenAI Responses requests into Gemini Interactions requests.

It aims to preserve original protocol capabilities and semantics within the bounds
supported by the target protocol. Because the two protocols differ in structure,
features, and interaction models, full equivalence is not guaranteed and unsupported
features are not forcibly emulated.

- The gateway accepts only an array for top-level `input`, not a plain string
  (e.g., `input: "hello"` is rejected).
- Individual items inside `input` may accept `content` as a string (gateway rule,
  not a provider requirement).
*/

type GeminiVisionStruct struct {
	Data     string `json:"data"`
	MimeType string `json:"mime_type"`
}

type ResponseNativeVisonItem struct {
	ImageUrl string `json:"image_url"`
	FileData string `json:"file_data"`
}

func ParseBase64Data(data string) (jsontext.Value, error) {
	var GeminiVisionItem GeminiVisionStruct

	before, after, found := strings.Cut(data, ",")
	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)

	if !found || !strings.HasPrefix(before, "data:") ||
		!strings.HasSuffix(before, ";base64") {
		return nil, fmt.Errorf("invalid base64 data")
	}

	mimeType := strings.TrimPrefix(strings.TrimSuffix(before, ";base64"), "data:")
	GeminiVisionItem.MimeType = mimeType
	GeminiVisionItem.Data = after

	if mimeType == "" || after == "" {
		return nil, errors.New("empty MIME type or media data")
	}

	dataBytes, err := json.Marshal(GeminiVisionItem)
	if err != nil {
		return nil, err
	}

	return dataBytes, nil
}

func ResponseVisionToGemini(c *ItemContentToGemini) error {
	var ResponseNative ResponseNativeVisonItem
	if err := json.Unmarshal(c.Extra, &ResponseNative); err != nil {
		return fmt.Errorf("unmarshal response to Gemini native vison item fail, %w", err)
	}

	var (
		data jsontext.Value
		err  error
	)

	switch c.Type {
	case "input_file":
		c.Type = "document"
		data, err = ParseBase64Data(ResponseNative.FileData)

	case "input_image":
		c.Type = "image"
		data, err = ParseBase64Data(ResponseNative.ImageUrl)

	default:
		return fmt.Errorf("unknown type %q", c.Type)

	}

	if err != nil {
		return fmt.Errorf("unmarshal response to Gemini file fail, %w", err)
	}
	c.Extra = data
	return nil
}

type GenerationConfigs struct {
	ToolChoice        string `json:"tool_choice"`
	ThinkingLevel     string `json:"thinking_level,omitzero"`
	ThinkingSummaries string `json:"thinking_summaries,omitzero"`
}

type ToolToGemini map[string]jsontext.Value

type ItemContentToGemini struct {
	Type        string          `json:"type"`
	Annotations *jsontext.Value `json:"annotations,omitzero"`
	Extra       jsontext.Value  `json:",embed"`
}

type SnapItemContentToGemini ItemContentToGemini

func (c *ItemContentToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	// This converter handles only text, image, and document inputs from OpenAI Responses.
	// Richer Gemini Interactions multimodal extensions are outside the current scope.
	if err := json.UnmarshalDecode(dec, (*SnapItemContentToGemini)(c)); err != nil {
		return err
	}

	switch c.Type {
	case "input_text", "output_text":
		c.Type = "text"
		// Drop annotations here; many fields cannot be mapped cleanly across protocols
		// (e.g., web_search citation indices use different coordinate systems between OpenAI and Gemini).
		if c.Annotations != nil {
			c.Annotations = nil
		}

	case "input_file", "input_image":
		return ResponseVisionToGemini(c)

	default:
		return fmt.Errorf("unsupported OpenAI content type: %q", c.Type)
	}
	return nil
}

type MessageContentToGemini []ItemContentToGemini

type InputItemToGemini struct {
	IsSkip bool   `json:"-"`
	Type   string `json:"type"`

	// Although some Gemini docs list `name` as optional, the backend rejects requests
	// when this field is omitted.
	Name *string `json:"name,omitzero"`

	// CallID correlates tool calls and results across items.
	// Cleared on function_call after historical name resolution, and retained on
	// function_result for final serialization.
	CallID *string `json:"call_id,omitzero"`

	Role    *string                `json:"role,omitzero"`
	Content MessageContentToGemini `json:"content,omitempty"`

	FuncExtra *jsontext.Value `json:",embed"`
}

func (m *MessageContentToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	// Gemini also accepts string content directly; normalize to an array item per gateway convention.
	case '"':
		var s string
		if err := json.UnmarshalDecode(dec, &s); err != nil {
			return err
		}

		extra, err := json.Marshal(struct {
			Text string `json:"text"`
		}{
			Text: s,
		})
		if err != nil {
			return err
		}

		*m = MessageContentToGemini{{
			Type:  "text",
			Extra: extra,
		},
		}
		return nil

	case '[':
		var rawContent []ItemContentToGemini

		if err := json.UnmarshalDecode(dec, &rawContent); err != nil {
			return err
		}

		*m = rawContent

	default:
		return fmt.Errorf("unsupported message content kind: %q", dec.PeekKind())
	}

	return nil
}

type SnapInputItemToGemini InputItemToGemini

func (item *InputItemToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*SnapInputItemToGemini)(item)); err != nil {
		return err
	}

	if item.Type == "" {
		return errors.New("missing type field")
	}
	switch item.Type {
	case "web_search_call", "reasoning":
		item.IsSkip = true

	case "message":
		if item.Role == nil {
			return errors.New("OpenAI message missing role")
		}
		if item.FuncExtra != nil {
			slog.Error("Unexpected FuncExtra in a non-function item", "item", item)
			return errors.New("unexpected extra fields in OpenAI message")
		}

		switch *item.Role {
		// Gemini Interactions does not support input-level system/developer messages.
		// Hoisting them into top-level system_instruction cannot preserve historical semantics,
		// so they are skipped.
		case "system", "developer":
			item.IsSkip = true

		case "user":
			item.Type = "user_input"

		case "assistant":
			item.Type = "model_output"

		default:
			return errors.New(fmt.Sprintf("unknown role %s", *item.Role))
		}

		item.Role = nil

	case "function_call":
		/*
			Gemini Interactions function_call protocol differences:

			1. Streaming step.delta / arguments_delta:
			   `arguments` is a JSON string carrying partial argument text chunks.

			2. Non-streaming function_call:
			   `arguments` is a JSON object.

			3. Stateless historical replay function_call:
			   `arguments` must be restored as a JSON object rather than a JSON string.

			Note:
			OpenAI Responses always represents function_call.arguments as a JSON string.
			When converting OpenAI history to Gemini, pass the raw JSON object value
			directly without keeping it as a string or double-marshaling.

			This rule applies only to function_call.arguments, not to function_result.result[].text.
		*/
		item.Content = nil
		if item.FuncExtra == nil {
			return errors.New("missing function extra field")
		}
		var rawCall struct {
			// OpenAI fc_id; Gemini has no corresponding field.
			ID string `json:"id"`

			Arguments string `json:"arguments"`
		}

		if err := json.Unmarshal(*item.FuncExtra, &rawCall); err != nil {
			return err
		}

		if item.CallID == nil || *item.CallID == "" {
			return fmt.Errorf(" Gemini missing call ID field")
		}

		args := jsontext.Value(rawCall.Arguments)
		if !args.IsValid() || args.Kind() != '{' {
			return errors.New("invalid arguments")
		}

		dataBytes, err := json.Marshal(struct {
			ID        string         `json:"id"`
			Arguments jsontext.Value `json:"arguments"`
		}{
			// Under function_call, Gemini expects call_id in the `id` field.

			ID:        *item.CallID,
			Arguments: args,
		})
		if err != nil {
			return err
		}

		*item.FuncExtra = dataBytes

	case "function_call_output":
		item.Content = nil
		if item.FuncExtra == nil {
			return errors.New("missing function extra field")
		}
		item.Type = "function_result"

		var rawCallOutput struct {
			Output string `json:"output"`
		}

		if item.CallID == nil || *item.CallID == "" {
			return fmt.Errorf(" Gemini missing call ID field")
		}

		if err := json.Unmarshal(*item.FuncExtra, &rawCallOutput); err != nil {
			return err
		}

		// OpenAI function_call_output and Gemini function_result differ in result structure.
		// Only string output is currently supported, mapped to a single Gemini text item.
		// Array-form outputs are not handled yet to avoid unverified multimodal mapping.
		dataBytes, err := json.Marshal(struct {
			// Name string `json:"name"`
			// Although function_result.name is documented as optional, Gemini rejects
			// requests missing it in both stateless and stateful interactions
			// (verified against the native API on 2026-11-24).

			Result []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"result"`
		}{
			Result: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{
					Type: "text",
					Text: rawCallOutput.Output,
				},
			},
		})
		if err != nil {
			return err
		}

		*item.FuncExtra = dataBytes

	default:
		return errors.New(" field Gemini invalid item type field")
	}

	return nil
}

type ResponsesNativeReasoning struct {
	Effort  provider.EffortGear  `json:"effort,omitzero"`
	Summary provider.SummaryGear `json:"summary,omitzero"`
}

type SnapReasoning ResponsesNativeReasoning

func (item *ResponsesNativeReasoning) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if kind := dec.PeekKind(); kind != '{' {
		return fmt.Errorf("reasoning config must be an object, got %v", kind)
	}

	if err := json.UnmarshalDecode(dec,
		(*SnapReasoning)(item),
		provider.GearUnmarshalOptions(provider.Gemini)); err != nil {

		return fmt.Errorf("reasoning Config to Gemini error: %w", err)
	}

	return nil

}

type GeminiResponse struct {
	SystemInstruction string  `json:"system_instruction"`
	InteractionID     *string `json:"previous_interaction_id,omitzero"`
	Store             bool    `json:"store"`
	Stream            bool    `json:"stream"`
	Model             string  `json:"model"`

	Tools []ToolToGemini      `json:"tools"`
	Input []InputItemToGemini `json:"input"`

	Reasoning *ResponsesNativeReasoning `json:"reasoning,omitzero"`

	GenerationConfig GenerationConfigs `json:"generation_config"`
}

type SnapGeminiResponse GeminiResponse

func (g *GeminiResponse) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapGeminiResponse)(g)); err != nil {
		return fmt.Errorf("responses to Gemini error: %w", err)
	}

	if g.Reasoning == nil {
		return nil
	}

	g.GenerationConfig.ThinkingLevel = string(g.Reasoning.Effort)
	g.GenerationConfig.ThinkingSummaries = string(g.Reasoning.Summary)

	g.Reasoning = nil
	return nil
}

func (t *ToolToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*map[string]jsontext.Value)(t)); err != nil {
		return err
	}

	delete(*t, "strict")

	return nil
}

func NewGeminiResponse() GeminiResponse {
	return GeminiResponse{
		SystemInstruction: schemas.SystemPrompt,
		Store:             true,
		GenerationConfig: GenerationConfigs{
			ToolChoice: "auto",
		},
	}
}

func (g *GeminiResponse) ResolveFunctionNames() {
	// ResolveFunctionNames correlates tool names across Gemini history and cleans protocol fields.
	//
	// It does not enforce strict call/result pairing; instead it correlates items by call_id
	// to populate function_result.name where possible and clears the temporary CallID on
	// function_call items. Unmatched historical items are not blocked at this stage.
	//
	// This method only ensures valid historical protocol output and is independent of
	// mixed local+remote tool continuation, which relies on the gateway's ToolCache.
	callMapping := make(map[string]*string)
	resultIndexes := make([]int, 0)

	for idx, item := range g.Input {
		switch item.Type {
		case "function_call":
			g.Input[idx].CallID = nil

			if item.CallID == nil {
				continue
			}

			if item.Name == nil || *item.Name == "" {
				continue
			}

			callMapping[*item.CallID] = item.Name

		case "function_result":
			if item.CallID == nil {
				continue
			}

			resultIndexes = append(resultIndexes, idx)
		}
	}

	for _, index := range resultIndexes {
		if g.Input[index].CallID == nil {
			continue
		}

		name, ok := callMapping[*g.Input[index].CallID]
		if !ok {
			continue
		}

		g.Input[index].Name = name
	}
}
