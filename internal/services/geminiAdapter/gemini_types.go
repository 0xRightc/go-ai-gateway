package geminiAdapter

import (
	"fmt"
	"go-ai-gateway/internal/services/geminiConverter"
)

type CompletedTypes struct {
	Type     string                            `json:"type"`
	Response geminiConverter.GeminiInteraction `json:"response"`
}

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

type AddedEvent struct {
	Type        string `json:"type"`
	OutputIndex int    `json:"output_index"`
	Item        struct {
		Id   string `json:"id"`
		Type string `json:"type"`

		CallID string `json:"call_id"`
		Name   string `json:"name"`
	} `json:"item"`
}
