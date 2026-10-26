package schemas

import (
	"context"
	"go-ai-gateway/internal/provider"
)

type WebUIHeaders struct {
	Username  string `json:"x-openwebui-user-name"`
	UserID    string `json:"x-openwebui-user-id"`
	UserEmail string `json:"x-openwebui-user-email"`

	UserRole string `json:"x-openwebui-user-role"`
	CharID   string `json:"x-openwebui-chat-id"`

	IsTask string `json:"x-openwebui-task"`

	MessageID string `json:"x-openwebui-message-id"`
	ParentID  string `json:"x-openwebui-parent-message-id"`
}

type Request struct {
	Method   string
	Stream   bool
	Path     string
	Provider provider.Name

	ReqCtx       context.Context
	WebUIHeaders WebUIHeaders

	Body []byte
}
