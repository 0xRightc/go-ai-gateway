package schemas

import (
	"context"
	"go-ai-gateway/internal/provider"
	"net/http"
)

type WebUIHeaders struct {
	Username  string // X-OpenWebUI-User-Name
	UserID    string // X-OpenWebUI-User-Id
	UserEmail string // X-OpenWebUI-User-Email

	UserRole string // X-OpenWebUI-User-Role
	ChatID   string // X-OpenWebUI-Chat-Id

	IsTask string // X-OpenWebUI-Task

	MessageID string // X-OpenWebUI-Message-Id
	ParentID  string // X-OpenWebUI-Parent-Message-Id
}

func BuildWebUICtx(r *http.Request) WebUIHeaders {
	schema := WebUIHeaders{
		Username:  r.Header.Get("X-OpenWebui-User-Name"),
		UserID:    r.Header.Get("X-OpenWebui-User-Id"),
		UserEmail: r.Header.Get("X-OpenWebui-User-Email"),
		UserRole:  r.Header.Get("X-OpenWebui-User-Role"),
		ChatID:    r.Header.Get("X-OpenWebui-Chat-Id"),
		IsTask:    r.Header.Get("X-OpenWebui-Task"),
		MessageID: r.Header.Get("X-OpenWebui-Message-Id"),
		ParentID:  r.Header.Get("X-OpenWebUI-Parent-Message-Id"),
	}

	return schema
}

type Request struct {
	Method   string
	Stream   bool
	Path     string
	Provider provider.Name

	ReqCtx       context.Context
	WebUIHeaders WebUIHeaders
	IsTask       bool

	Body []byte
}
