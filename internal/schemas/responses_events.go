package schemas

import "encoding/json/jsontext"

type ResponseOutputItemAdded struct {
	Type string `json:"type"`
	Item struct {
		Id   string `json:"id"`
		Type string `json:"type"`

		CallID string `json:"call_id"`
		Name   string `json:"name"`
	} `json:"item"`

	OutputIndex int `json:"output_index"`
}

type ResponseFuncCallArgumentsDelta struct {
	Type        string `json:"type"`
	Delta       string `json:"delta"`
	ItemID      string `json:"item_id"`
	OutputIndex int    `json:"output_index"`
	Sequence    int    `json:"sequence_number"`
}

type ResponseFuncCallDone struct {
	Type        string         `json:"type"`
	Arguments   jsontext.Value `json:"arguments"`
	ItemID      string         `json:"item_id"`
	OutputIndex int            `json:"output_index"`
	Sequence    int            `json:"sequence_number"`
}

type ResponseItemDone struct {
	Type string `json:"type"`
	Item struct {
		Type   string `json:"type"`
		CallID string `json:"call_id"`
	} `json:"item"`
	OutputIndex int `json:"output_index"`
}

type ResponseMetrics struct {
	RespID    string `json:"id"`
	CreatedAt int64  `json:"created_at"`
	Model     string `json:"model"`
	Usage     struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		TotalTokens        int64 `json:"total_tokens"`
		InputTokensDetails struct {
			CachedTokens int64          `json:"cached_tokens"`
			ExtraUsage   jsontext.Value `json:",embed"`
		} `json:"input_tokens_details"`
		ExtraUsage jsontext.Value `json:",embed"`
	} `json:"usage"`
}

// OpenaiOutputItem represents an output item in the OpenAI Responses protocol.
type OpenaiOutputItem struct {
	Type string `json:"type"`
	ID   string `json:"id"`

	Extra jsontext.Value `json:",embed"`
}

// ResponseCompleted represents the completion event in the OpenAI Responses protocol.
// It also applies to other providers returning a compatible Responses structure.

type ResponseCompleted struct {
	Type     string `json:"type"`
	Response struct {
		ResponseMetrics
		Output []OpenaiOutputItem `json:"output"`
		Extra  jsontext.Value     `json:",embed"`
	} `json:"response"`

	Extra jsontext.Value `json:",embed"`
}
