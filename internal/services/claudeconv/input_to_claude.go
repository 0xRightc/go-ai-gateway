package claudeconv

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"slices"
	"strings"
)

/*
This module converts OpenAI Responses API requests into Claude Messages API requests.

Using the OpenAI Responses protocol as the unified input format, it maps
heterogeneous provider capabilities as losslessly as possible while preserving
original request semantics.

Main responsibilities:
  1. Field mapping and intermediate data transformation.
  2. Content normalization for text, image, and document blocks.
  3. Conversion between function_call / function_call_output and Claude tool blocks.
  4. Mapping of reasoning effort, thinking, and related generation parameters.
  5. In-place two-pointer filtering of skipped messages and coalescing of consecutive same-role messages.
  6. Applying gateway default parameters and override policies.
  7. Constructing the final Claude Messages API request payload.

Because upstream providers differ in protocol structure, state management, and model
capabilities, lossless cross-provider conversion is not guaranteed for every feature.
*/

type DataType struct {
	File  string `json:"file_data"`
	Image string `json:"image_url"`
}

type ClaudeMediaSourceItem struct {
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

func extraBase64(media string) (jsontext.Value, error) {
	before, after, found := strings.Cut(media, ",")

	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)

	if !found ||
		!strings.HasPrefix(before, "data:") ||
		!strings.HasSuffix(before, ";base64") ||
		after == "" {
		return nil, fmt.Errorf(`"data:%s" is Invalid`, before)
	}

	mediaType := strings.TrimSpace(
		strings.TrimSuffix(strings.TrimPrefix(before, "data:"), ";base64"),
	)

	if mediaType == "" {
		return nil, fmt.Errorf(`"data:%s" is Invalid`, before)
	}

	var mediaSource ClaudeMediaSourceItem
	mediaSource.Source.Type = "base64"
	mediaSource.Source.MediaType = mediaType
	mediaSource.Source.Data = after

	dataBytes, err := json.Marshal(mediaSource)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal ClaudeMediaSourceItem")
	}

	return dataBytes, nil

}

func mediaHelper(c *ContentItem) error {
	var data DataType
	if err := json.Unmarshal(c.Extra, &data); err != nil {
		return fmt.Errorf("VisonAndFileHelper unmarshal json data error: %v", err)
	}

	var media string

	switch c.Type {
	case "input_file":

		c.Type = "document"
		media = data.File

	case "input_image":
		c.Type = "image"
		media = data.Image
	default:
		return errors.New("VisonAndFileHelper json data is empty")
	}

	dataBytes, err := extraBase64(media)
	if err != nil {
		return fmt.Errorf("VisonAndFileHelper extraBase64 error: %v", err)
	}
	c.Extra = dataBytes

	return nil
}

type CacheConfig struct {
	Type string `json:"type"`
	TTL  string `json:"ttl"`
}
type ToolConfig struct {
	Type                   string `json:"type"`
	DisableParallelToolUse bool   `json:"disable_parallel_tool_use"`
}

type ToolToClaude map[string]jsontext.Value

//type SnapToolToClaude ToolToClaude
//
//func (t *ToolToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
//	if err := json.UnmarshalDecode(dec, (*SnapToolToClaude)(t)); err != nil {
//		return err
//	}
//
//	baseMap := *t
//	inputSchema, ok := baseMap["parameters"]
//	if !ok {
//		return fmt.Errorf("claudeconv tool does not have a 'parameters' property")
//	}
//
//	baseMap["input_schema"] = inputSchema
//	delete(baseMap, "parameters")
//	delete(baseMap, "type")
//
//	return nil
//}

type ContentItem struct {
	Type string `json:"type"`

	// Text holds plain text content for Claude during heterogeneous conversion.
	Text string `json:"text,omitzero"`

	Extra jsontext.Value `json:",embed"`
}

type SnapContentItem ContentItem

func (c *ContentItem) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapContentItem)(c)); err != nil {
		return fmt.Errorf("claudeconv unmarshalling content item: %w", err)
	}

	switch c.Type {
	case "input_text", "output_text":
		c.Type = "text"
		c.Extra = nil

	case "input_image", "input_file":
		return mediaHelper(c)

	case "reasoning_text":
		// Allowed during decoding only; overwritten by the outer reasoning branch.
		return nil

	default:
		return fmt.Errorf("claudeconv content item type %s is not supported", c.Type)

	}

	return nil
}

type ContentItems []ContentItem

func (t *ContentItems) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case '"':
		token, err := dec.ReadToken()
		if err != nil {
			return fmt.Errorf("claudeconv ContentItems cannot read token: %w", err)
		}

		*t = ContentItems{{
			Type: "text",
			Text: token.String(),
		}}
		return nil

	case '[':
		return errors.ErrUnsupported

	default:
		return fmt.Errorf("claudeconv invalid JSON content item type %q", dec.PeekKind())

	}
}

type InputItemToClaude struct {
	IsSkip bool `json:"-"`

	Role string `json:"role"`

	Type    *string      `json:"type,omitzero"`
	Content ContentItems `json:"content,omitzero"`

	FuncExtra jsontext.Value `json:",embed"`
}

type SnapInputItemToClaude InputItemToClaude

func (item *InputItemToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapInputItemToClaude)(item)); err != nil {
		return fmt.Errorf("claudeconv input_item_to_claude: %w", err)
	}

	if item.Type == nil {
		return errors.New("missing type field")
	}

	switch *item.Type {
	case "web_search_call":
		item.IsSkip = true

	case "reasoning":
		/*
			Mapping between Claude Thinking Blocks and OpenAI Reasoning Items:

			1. Protocol Differences
			   An OpenAI Reasoning Item can contain multiple summary entries, whereas a
			   Claude Thinking Block uses a single string `thinking` field paired with
			   an independent `signature`.

			   Because the gateway maps Thinking Blocks and Reasoning Items 1:1 during
			   response conversion, any gateway-produced Claude Reasoning Item has
			   either 0 or 1 summary entry.

			2. Observed Upstream Behavior (2026-12-10, claude-haiku-5-5 packet capture)
			   Tool-call continuation tests under adaptive thinking + summarized mode:
			     1. Empty `thinking` string with original `signature`: succeeds.
			     2. Modified `thinking` text with original `signature`: succeeds.
			     3. Missing `thinking` field: HTTP 400 (Field required).
			     4. Both `thinking` and `signature` empty: HTTP 400.
			     5. Omitting the entire Thinking Block: succeeds.

			   In these tests, the `thinking` field had to be present, though the server
			   did not enforce consistency between visible summary text and the original
			   signature. Omitting the block succeeds but may degrade reasoning continuity.

			3. Gateway Conversion Policy
			   1. Skip the Reasoning Item when `encrypted_content` is empty to avoid
			      submitting an invalid Thinking Block upstream.
			   2. Restore summary[0].text into `thinking` when len(summary) == 1.
			   3. Keep `thinking` as "" when len(summary) == 0 or > 1 without truncating
			      or concatenating.
			   4. Never tag `thinking` with omitempty or omitzero; it must serialize even
			      when empty.

			4. Scope & Boundaries
			   The gateway guarantees mapping correctness only for Claude thinking data
			   it generated within the same provider and tool-call turn, not across
			   providers or models.

			   Having len(summary) == 1 does not prove the item originated from Claude,
			   nor does a non-empty encrypted_content guarantee a valid Claude signature.

			   This implementation does not query a database to identify reasoning origin
			   or store separate thinking state; it converts directly from the payload
			   with necessary fallbacks.

			   The observed tolerance above reflects empirical testing on a specific model
			   and API version and is not an official protocol guarantee.

			   Detailed validation notes:
			   https://github.com/0xRightc/llm-api-payloads/blob/main/claude/thinking_roundtrip_validation.md
		*/
		var reasoning struct {
			Summary []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"summary"`
			EncryptedContent string `json:"encrypted_content"`
		}

		if err := json.Unmarshal(item.FuncExtra, &reasoning); err != nil {
			return fmt.Errorf("claudeconv reasoning input_item_to_claude: %w", err)
		}

		if reasoning.EncryptedContent == "" {
			item.IsSkip = true
			return nil
		}

		var summaryToThinking string
		if len(reasoning.Summary) == 1 {
			summaryToThinking = reasoning.Summary[0].Text
		}

		dataBytes, err := json.Marshal(struct {
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
		}{
			Thinking:  summaryToThinking,
			Signature: reasoning.EncryptedContent,
		})
		if err != nil {
			return fmt.Errorf("claudeconv reasoning input_item_to_claude: %w", err)
		}

		content := ContentItems{{Type: "thinking", Extra: dataBytes}}

		item.Content = content

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "assistant"

	case "message":
		item.Type = nil
		item.FuncExtra = nil

		switch item.Role {
		case "user":
			if len(item.Content) == 0 ||
				slices.ContainsFunc(item.Content, func(c ContentItem) bool {
					return c.Type == "text" && c.Text == ""
				}) {
				return errors.New("invalid user content")
			}

		case "assistant":
			item.Content = slices.DeleteFunc(item.Content, func(item ContentItem) bool {
				if item.Type == "text" && item.Text == "" {
					return true
				}
				return false
			})

			if len(item.Content) == 0 {
				item.IsSkip = true
			}

		case "developer", "system":
			item.IsSkip = true

		default:
			return fmt.Errorf("unsupported role: %q", item.Role)

		}

	case "function_call":
		var baseFuncCall struct {
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCall); err != nil {
			return fmt.Errorf("claudeconv input_item_to_claude(function_call): %w", err)
		}

		if baseFuncCall.CallID == "" || baseFuncCall.Name == "" || baseFuncCall.Arguments == "" {
			return fmt.Errorf("claudeconv Context conversion: missing arguments for func_call ")
		}

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "assistant"

		args := jsontext.Value(baseFuncCall.Arguments)

		if !args.IsValid() || args.Kind() != '{' {
			return errors.New("invalid function arguments")
		}

		dataBytes, err := json.Marshal(struct {
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input jsontext.Value `json:"input"`
		}{
			ID:    baseFuncCall.CallID,
			Name:  baseFuncCall.Name,
			Input: args,
		})

		if err != nil {
			return fmt.Errorf("claudeconv input_item_to_claude: %w, base_data: %q", err, baseFuncCall)
		}

		item.Content = ContentItems{{Type: "tool_use", Extra: dataBytes}}

	case "function_call_output":
		var baseFuncCallOutput struct {
			CallID string         `json:"call_id"`
			Output jsontext.Value `json:"output"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCallOutput); err != nil {
			return fmt.Errorf("claudeconv input_item_to_claude(function_call_output): %w", err)
		}

		if !baseFuncCallOutput.Output.IsValid() || baseFuncCallOutput.Output.Kind() != '"' {
			return errors.New("invalid Output")
		}

		if baseFuncCallOutput.CallID == "" {
			return errors.New("missing tool result call_id")
		}

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "user"

		dataBytes, err := json.Marshal(struct {
			UseID   string         `json:"tool_use_id"`
			Content jsontext.Value `json:"content"`
		}{
			UseID:   baseFuncCallOutput.CallID,
			Content: baseFuncCallOutput.Output,
		})

		if err != nil {
			return fmt.Errorf("claudeconv input_item_to_claude(function_call_output): %w", err)
		}

		item.Content = ContentItems{{Type: "tool_result", Extra: dataBytes}}
	default:
		return fmt.Errorf("unknown type %q, item: %+v", *item.Type, *item)
	}

	return nil

}

type ResponsesReasoning struct {
	Effort  provider.EffortGear  `json:"effort,omitzero"`
	Summary provider.SummaryGear `json:"summary,omitzero"`
}
type SnapResponseReasoning ResponsesReasoning

func (c *ResponsesReasoning) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if kind := dec.PeekKind(); kind != '{' {
		return fmt.Errorf("reasoning config must be an object, got %v", kind)
	}

	if err := json.UnmarshalDecode(dec, (*SnapResponseReasoning)(c), provider.GearUnmarshalOptions(provider.Claude)); err != nil {
		return fmt.Errorf("claudeconv response_reasoning: %w", err)
	}
	return nil
}

type ClaudeOutputConfig struct {
	Effort provider.EffortGear `json:"effort,omitzero"`
}

type ThinkingConfig struct {
	Type    string `json:"type,omitzero"`
	Display string `json:"display,omitzero"`
}

type ClaudeRequestDto struct {
	MaxTokens *uint64 `json:"max_tokens"`
	System    string  `json:"system"`
	Model     string  `json:"model"`
	Stream    bool    `json:"stream"`

	Tools []ToolToClaude `json:"tools"`

	// Intermediate field holding OpenAI Responses `input`.
	NativeInput []InputItemToClaude `json:"input,omitzero"`

	Messages []InputItemToClaude `json:"messages"`

	// Intermediate field holding OpenAI Responses `reasoning` config.
	NativeReasoning *ResponsesReasoning `json:"reasoning,omitzero"`

	// Automatic cache breakpoint config (5m, 1h; 1.25x / 2.25x write pricing).
	CacheControl CacheConfig `json:"cache_control,omitzero"`

	// Claude effort gear output configuration.
	OutputConfig ClaudeOutputConfig `json:"output_config,omitzero"`
	// Claude thinking configuration.
	ThinkingConfig ThinkingConfig `json:"thinking,omitzero"`

	ToolChoice ToolConfig `json:"tool_choice"`
}

func (c *ClaudeRequestDto) coalesceMessages() {
	write := 0

	for read := range c.NativeInput {
		if c.NativeInput[read].IsSkip {
			continue
		}

		if write > 0 &&
			c.NativeInput[write-1].Role == c.NativeInput[read].Role {
			c.NativeInput[write-1].Content = append(
				c.NativeInput[write-1].Content,
				c.NativeInput[read].Content...,
			)

			continue

		}

		c.NativeInput[write] = c.NativeInput[read]
		write++
	}

	clear(c.NativeInput[write:])
	c.Messages = c.NativeInput[:write]
	c.NativeInput = nil

}

type SnapCladeRequestDto ClaudeRequestDto

func (c *ClaudeRequestDto) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*SnapCladeRequestDto)(c),
		provider.GearUnmarshalOptions(provider.Claude)); err != nil {

		return fmt.Errorf("claudeconv claude_request_dto: %w", err)
	}

	if c.NativeReasoning == nil {
		return nil
	}

	c.OutputConfig = ClaudeOutputConfig{
		Effort: c.NativeReasoning.Effort,
	}
	if c.NativeReasoning.Summary != "" {
		c.ThinkingConfig = ThinkingConfig{
			Type:    "adaptive",
			Display: "summarized",
		}
	}
	c.NativeReasoning = nil

	return nil
}

func NewClaudeRequestDto(body io.ReadCloser, pCfg configstore.ProviderConfig) (ClaudeRequestDto, error) {
	var claudeSchema ClaudeRequestDto
	if err := json.UnmarshalRead(body, &claudeSchema); err != nil {
		return claudeSchema, fmt.Errorf("claudeconv claude_request_dto: %w", err)
	}

	if claudeSchema.MaxTokens == nil {
		claudeSchema.MaxTokens = pCfg.MaxOutputTokens
	}

	claudeSchema.System = schemas.SystemPrompt
	claudeSchema.ToolChoice = ToolConfig{
		Type:                   "auto",
		DisableParallelToolUse: false,
	}

	claudeSchema.CacheControl = CacheConfig{}

	if pCfg.CacheControl != "" {
		claudeSchema.CacheControl = CacheConfig{
			Type: "ephemeral",
			TTL:  string(pCfg.CacheControl),
		}
	}

	claudeSchema.coalesceMessages()

	return claudeSchema, nil
}
