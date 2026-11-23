package schemas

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
