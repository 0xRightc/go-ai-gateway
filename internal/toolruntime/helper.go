package toolruntime

import (
	"cmp"
	"encoding/json/jsontext"
	"encoding/json/v2"
)

type ErrMode string

const (
	NotFound        ErrMode = "NotFound"
	InvalidArgs     ErrMode = "InvalidArgs"
	ExecutionFailed ErrMode = "ExecutionFailed"
)

type ExecuteErrorType struct {
	Error    bool    `json:"error"`
	ErrCode  ErrMode `json:"Code"`
	ToolName string  `json:"toolName"`
	Message  string  `json:"message"`
	Guidance string  `json:"guidance"`
}

func buildErrorDesc(toolName string, mode ErrMode, cause ...string) jsontext.Value {
	errData := ExecuteErrorType{
		Error:    true,
		ErrCode:  mode,
		ToolName: toolName,
	}

	caseMsg := "Unknown error"
	if len(cause) > 0 {
		caseMsg = cmp.Or(cause[0], caseMsg)
	}

	switch mode {
	case NotFound:
		errData.Message = "The requested tool is not registered."
		errData.Guidance = "Do not retry with the same tool name."

	case ExecutionFailed:
		errData.Message = caseMsg
		errData.Guidance = "Retry only if the underlying issue can be resolved."

	case InvalidArgs:
		errData.Message = caseMsg
		errData.Guidance = "Correct the arguments according to the tool schema before retrying."

	default:
		errData.Message = caseMsg
		errData.Guidance = "The tool could not complete the request."
	}

	dataBytes, _ := json.Marshal(errData)

	return dataBytes

}
