package schemas

import "encoding/json/jsontext"

/*
800K ≈ GPT-6 系列 1,050,000 Token 上下文窗口的 76%。

当前目标模型采用统一压缩阈值，暂不引入 YAML 动态配置，
避免为单一参数增加额外的配置维护成本。

未来若接入上下文窗口较小的模型，或需要按模型区分压缩策略，
再考虑调整为模型级配置。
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

type OpenAIRespDTO struct {
	Instructions string                      `json:"instructions"`
	Stream       bool                        `json:"stream"`
	Model        string                      `json:"model"`
	Tools        []map[string]jsontext.Value `json:"tools"`
	Input        []map[string]any            `json:"input"`

	RespID *string `json:"previous_response_id,omitzero"`
	Store  bool    `json:"store"`

	ToolChoice string `json:"tool_choice"`

	// 暂不主动设置，nil 时不发送该字段，使用 OpenAI 默认的并行工具调用行为。
	ParallelToolCalls *bool `json:"parallel_tool_calls,omitzero"`

	/*	Deprecated by OpenAI, retained as overflow fallback
		Remove when the API stops accepting it.
		Truncation string `json:"truncation"`*/

	ContextManagement []CompactThreshold `json:"context_management"`
}

func NewOpenAIReqDTO() *OpenAIRespDTO {
	return &OpenAIRespDTO{
		Instructions:      SystemPrompt,
		Tools:             make([]map[string]jsontext.Value, 0),
		Input:             make([]map[string]any, 0),
		Store:             true,
		ToolChoice:        "auto",
		ContextManagement: NewCompactThreshold(),
	}
}
