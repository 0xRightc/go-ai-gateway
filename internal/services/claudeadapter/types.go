package claudeadapter

import "fmt"

type ClaudeError struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Param   string `json:"param"`
}

func (c ClaudeError) Error() string {
	return fmt.Sprintf("Claude SSE Error. Code:%s Message: %s", c.Code, c.Message)
}
