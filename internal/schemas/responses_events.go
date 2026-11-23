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
		Type string `json:"type"`
	}
	OutputIndex int `json:"output_index"`
}
