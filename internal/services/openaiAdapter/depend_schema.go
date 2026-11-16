package openaiAdapter

import (
	"encoding/json"
	"encoding/json/jsontext"
	"fmt"
)

type OpenaiEventRoute struct {
	EventType string `json:"type"`
}

type OpenaiSSEError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e OpenaiSSEError) Error() string {
	return fmt.Sprintf("OpenAi SSE error (%s): %s", e.Code, e.Message)
}

type OpenaiFailedError struct {
	Type     string `json:"type"`
	Response struct {
		ID     string `json:"id"`
		Status string `json:"status"`

		Error OpenaiSSEError `json:"error"`
	} `json:"response"`
}

func (e OpenaiFailedError) Error() string {
	return fmt.Sprintf(
		"OpenAI failed resp_id: %s, error: %s",
		e.Response.ID,
		e.Response.Error.Error(),
	)
}

type OpenaiSSEAdded struct {
	Type string `json:"type"`
	Item struct {
		Id   string `json:"id"`
		Type string `json:"type"`

		CallID string `json:"call_id"`
		Name   string `json:"name"`
	} `json:"item"`

	OutputIndex int `json:"output_index"`
}

type OpenaiDelta struct {
	Type        string `json:"type"`
	Delta       string `json:"delta"`
	ItemID      string `json:"item_id"`
	OutputIndex int    `json:"output_index"`
	Sequence    int    `json:"sequence_number"`
}

type OpenaiFuncDone struct {
	Type        string          `json:"type"`
	Arguments   json.RawMessage `json:"arguments"`
	ItemID      string          `json:"item_id"`
	OutputIndex int             `json:"output_index"`
	Sequence    int             `json:"sequence_number"`
}

type OpenaiItemDone struct {
	Type string `json:"type"`
	Item struct {
		Type string `json:"type"`
	}
	OutputIndex int `json:"output_index"`
}

type OpenaiOutputItem struct {
	Type string `json:"type"`
	ID   string `json:"id"`

	Extra jsontext.Value `json:",embed"`
}

type OpenaiCompleted struct {
	Type     string `json:"type"`
	Response struct {
		RespID    string `json:"id"`
		CreatedAt int64  `json:"created_at"`
		Model     string `json:"model"`

		Output []OpenaiOutputItem `json:"output"`

		Usage struct {
			InputTokens  int64          `json:"input_tokens"`
			OutputTokens int64          `json:"output_tokens"`
			TotalTokens  int64          `json:"total_tokens"`
			ExtraUsage   jsontext.Value `json:",embed"`
		} `json:"usage"`

		Extra jsontext.Value `json:",embed"`
	} `json:"response"`

	Extra jsontext.Value `json:",embed"`
}

type FuncCallOutputItem struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}
