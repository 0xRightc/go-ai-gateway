package apiclient

import "io"

type ClientResult interface {
	isClientResult()
}

type JsonResult struct {
	Body []byte
}

func (r *JsonResult) isClientResult() {}

type StreamResult struct {
	Body io.ReadCloser
}

func (r *StreamResult) isClientResult() {}
