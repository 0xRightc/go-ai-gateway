package compatadapter

import "fmt"

type CompatError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e CompatError) Error() string {
	return fmt.Sprintf("Compat SSE error (%s): %s", e.Code, e.Message)
}

type CompatFailedError struct {
	Type     string `json:"type"`
	Response struct {
		ID     string `json:"id"`
		Status string `json:"status"`

		Error CompatError `json:"error"`
	} `json:"response"`
}

func (e CompatFailedError) Error() string {
	return fmt.Sprintf(
		"OpenAI failed resp_id: %s, error: %s",
		e.Response.ID,
		e.Response.Error.Error(),
	)
}
