package geminiadapter

import (
	"encoding/json/jsontext"
	"fmt"
)

type GeminiEventTypes struct {
	EventType string `json:"type"`
}

type GeminiError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (g GeminiError) Error() string {
	return fmt.Sprintf("Gemini SSE Error. Code:%s Message: %s", g.Code, g.Message)
}

type GeminiCompleted struct {
	Type     string `json:"type"`
	Response struct {
		RespID    string `json:"id"`
		CreatedAt int64  `json:"created_at"`
		Model     string `json:"model"`
		Usage     struct {
			InputTokens  int64          `json:"input_tokens"`
			OutputTokens int64          `json:"output_tokens"`
			TotalTokens  int64          `json:"total_tokens"`
			ExtraUsage   jsontext.Value `json:",embed"`
		} `json:"usage"`
	} `json:"response"`
}

type GeminiNativeFuncResult struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Name   string `json:"name"`
	Result []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"result"`
}

type GeminiNativeResponse struct {
	SystemInstruction string                   `json:"system_instruction"`
	InteractionID     *string                  `json:"previous_interaction_id,omitzero"`
	Store             bool                     `json:"store"`
	Stream            bool                     `json:"stream"`
	Model             string                   `json:"model"`
	Tools             jsontext.Value           `json:"tools"`
	Input             []GeminiNativeFuncResult `json:"input"`
	GenerationConfig  jsontext.Value           `json:"generation_config"`
}
