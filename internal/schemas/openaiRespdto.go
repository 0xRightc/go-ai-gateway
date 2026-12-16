package schemas

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/provider"
)

/*
Automatic context compaction is intentionally disabled by default.

Given the large context windows of the target models and the availability
of automatic prompt caching, compaction is not necessarily more cost-effective
and may compromise historical context fidelity.

The implementation is retained as an optional capability rather than a
default gateway behavior. Users who require automatic compaction may
enable it and adjust the threshold directly in the source code.

No YAML configuration is introduced at this stage, as there is currently
no practical need for runtime-configurable compaction policies.
*/
const defaultThreshold = 800_000

type CompactThreshold struct {
	Type      string `json:"type"`
	Threshold int    `json:"compact_threshold"`
}

func NewCompactThreshold() []CompactThreshold {
	return []CompactThreshold{
		{
			Type:      "compaction",
			Threshold: defaultThreshold,
		},
	}
}

type ReasoningConfig struct {
	Effort  provider.EffortGear           `json:"effort,omitzero"`
	Summary provider.SummaryGear          `json:"summary,omitzero"`
	Mode    provider.ReasoningModeGear    `json:"mode,omitzero"`
	Context provider.ReasoningContextGear `json:"context,omitzero"`
}

type SnapReasoningConfig ReasoningConfig

func (r *ReasoningConfig) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if kind := dec.PeekKind(); kind != '{' {
		return fmt.Errorf("reasoning config must be an object, got %v", kind)
	}

	var data SnapReasoningConfig

	if err := json.UnmarshalDecode(dec, &data, provider.GearUnmarshalOptions(provider.Openai)); err != nil {
		return fmt.Errorf("unmarshal snap reasoning config: %w", err)
	}

	*r = ReasoningConfig(data)
	return nil
}

type OpenAIRespDTO struct {
	Instructions string                      `json:"instructions"`
	Stream       bool                        `json:"stream"`
	Model        string                      `json:"model"`
	Tools        []map[string]jsontext.Value `json:"tools"`
	Input        []map[string]jsontext.Value `json:"input"`

	RespID *string `json:"previous_response_id,omitzero"`
	Store  bool    `json:"store"`

	Reasoning ReasoningConfig `json:"reasoning,omitzero"`

	ToolChoice string `json:"tool_choice"`

	// Left unset by default; omitted when nil to use OpenAI's default parallel tool call behavior.
	ParallelToolCalls *bool `json:"parallel_tool_calls,omitzero"`

	/*	Deprecated by OpenAI, retained as overflow fallback
		Remove when the API stops accepting it.
		Truncation string `json:"truncation"`*/

	ContextManagement []CompactThreshold `json:"context_management,omitzero"`
}

func NewOpenAIReqDTO() *OpenAIRespDTO {
	return &OpenAIRespDTO{
		Instructions: SystemPrompt,
		Tools:        make([]map[string]jsontext.Value, 0),
		Input:        make([]map[string]jsontext.Value, 0),
		Store:        true,

		ToolChoice: "auto",
		//ContextManagement: NewCompactThreshold(),
	}
}
