package schemas

import "go-ai-gateway/internal/provider"

type CompactThreshold struct {
	Type      string `json:"type"`
	Threshold int    `json:"compact_threshold"`
}

func NewCompactThreshold(threshold int) []CompactThreshold {
	return []CompactThreshold{
		{
			Type:      "compaction",
			Threshold: threshold,
		},
	}
}

type OpenAIRespDTO struct {
	Instructions string           `json:"instructions"`
	Stream       bool             `json:"stream"`
	Model        string           `json:"model"`
	Tools        []map[string]any `json:"tools"`
	Input        []map[string]any `json:"input"`

	RespID *string `json:"previous_response_id,omitempty"`
	Store  bool    `json:"store"`

	ToolChoice        string `json:"tool_choice"`
	ParallelToolCalls bool   `json:"parallel_tool_calls"`

	// Deprecated by OpenAI, retained as overflow fallback
	// Remove when the API stops accepting it.
	//Truncation string `json:"truncation"`

	ContextManagement *[]CompactThreshold `json:"context_management,omitempty"`
}

func NewOpenAIReqDTO() *OpenAIRespDTO {
	return &OpenAIRespDTO{
		Instructions: GetPromptTemplate(provider.Openai),
		Tools:        make([]map[string]any, 0),
		Input:        make([]map[string]any, 0),
		Store:        true,
		ToolChoice:   "auto",
	}
}
