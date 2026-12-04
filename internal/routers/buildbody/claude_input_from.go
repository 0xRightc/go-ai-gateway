package buildbody

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/provider"
)

type CacheConfig struct {
	Type string `json:"type"`
	TTL  string `json:"ttl"`
}
type ToolConfig struct {
	Type                   string `json:"type"`
	DisableParallelToolUse bool   `json:"disable_parallel_tool_use"`
}

type ToolToClaude map[string]jsontext.Value

type SnapToolToClaude ToolToClaude

func (t *ToolToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapToolToClaude)(t)); err != nil {
		return err
	}

	baseMap := *t
	inputSchema, ok := baseMap["parameters"]
	if !ok {
		return fmt.Errorf("claudeConverter tool does not have a 'parameters' property")
	}

	baseMap["input_schema"] = inputSchema
	delete(baseMap, "parameters")
	delete(baseMap, "type")

	return nil
}

type ContentItem struct {
	Type  string         `json:"type"`
	Extra jsontext.Value `json:",embed"`
}

type InputItemToClaude struct {
	IsSkip bool   `json:"-"`
	Role   string `json:"role"`

	Type    *string       `json:"type,omitzero"`
	Content []ContentItem `json:"content,omitzero"`

	FuncExtra jsontext.Value `json:",embed"`
}

type SnapInputItemToClaude InputItemToClaude

func (item *InputItemToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapInputItemToClaude)(item)); err != nil {
		return fmt.Errorf("claudeConverter input_item_to_claude: %w", err)
	}

	if item.Type == nil {
		return errors.New("missing type field")
	}

	switch *item.Type {
	case "web_search_call", "reasoning":
		item.IsSkip = true

	case "message":
		item.Type = nil

	case "function_call":
		var baseFuncCall struct {
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCall); err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call): %w", err)
		}

		if baseFuncCall.CallID == "" || baseFuncCall.Name == "" || baseFuncCall.Arguments == "" {
			return fmt.Errorf("claudeConverter Context conversion: missing arguments for func_call ")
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
			return fmt.Errorf("claudeConverter input_item_to_claude: %w, base_data: %q", err, baseFuncCall)
		}

		item.Content = []ContentItem{
			{
				Type:  "tool_use",
				Extra: dataBytes,
			},
		}

	case "function_call_output":
		var baseFuncCallOutput struct {
			CallID string         `json:"call_id"`
			Output jsontext.Value `json:"output"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCallOutput); err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call_output): %w", err)
		}

		if !baseFuncCallOutput.Output.IsValid() || baseFuncCallOutput.Output.Kind() != '"' {
			return errors.New("invalid Output")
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
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call_output): %w", err)
		}

		item.Content = []ContentItem{
			{
				Type:  "tool_result",
				Extra: dataBytes,
			},
		}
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
		return fmt.Errorf("claudeConverter response_reasoning: %w", err)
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
	MaxTokens    *uint64     `json:"max_tokens"`
	System       string      `json:"system"`
	CacheControl CacheConfig `json:"cache_control"`
	Model        string      `json:"model"`
	Stream       bool        `json:"stream"`

	Tools    []ToolToClaude      `json:"tools"`
	Messages []InputItemToClaude `json:"messages"`

	NativeReasoning *ResponsesReasoning `json:"reasoning,omitzero"`
	OutPutConfig    ClaudeOutputConfig  `json:"out_put_config,omitzero"`
	ThinkingConfig  ThinkingConfig      `json:"thinking,omitzero"`
	ToolChoice      ToolConfig          `json:"tool_choice"`
}
type SnapCladeRequestDto ClaudeRequestDto

func (c *ClaudeRequestDto) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapCladeRequestDto)(c)); err != nil {
		return fmt.Errorf("claudeConverter claude_request_dto: %w", err)
	}

	if c.NativeReasoning == nil {
		return nil
	}

	c.OutPutConfig = ClaudeOutputConfig{
		Effort: c.NativeReasoning.Effort,
	}
	if c.NativeReasoning.Summary != "" {
		c.ThinkingConfig = ThinkingConfig{
			Type:    "adaptive",
			Display: "summarized",
		}
	}

	return nil
}
