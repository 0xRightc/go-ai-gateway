package schemas

import "encoding/json/jsontext"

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
	Summary string `json:"summary"`
}

type OpenAIRespDTO struct {
	Instructions string                      `json:"instructions"`
	Stream       bool                        `json:"stream"`
	Model        string                      `json:"model"`
	Tools        []map[string]jsontext.Value `json:"tools"`
	Input        []map[string]any            `json:"input"`

	RespID *string `json:"previous_response_id,omitzero"`
	Store  bool    `json:"store"`

	//Reasoning  ReasoningConfig `json:"reasoning"`

	ToolChoice string `json:"tool_choice"`

	// 暂不主动设置，nil 时不发送该字段，使用 OpenAI 默认的并行工具调用行为。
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
		Input:        make([]map[string]any, 0),
		Store:        true,

		//Reasoning: ReasoningConfig{Summary: "auto",},

		ToolChoice: "auto",
		//ContextManagement: NewCompactThreshold(),
	}
}
