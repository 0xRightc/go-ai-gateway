package frontend

import (
	"errors"
	"go-ai-gateway/internal/configstore"
	"net/http"
)

// OpenWebui:
//
//Username  string   X-OpenWebUI-User-Name
//UserID    string   X-OpenWebUI-User-Id
//UserEmail string   X-OpenWebUI-User-Email
//
//UserRole string    X-OpenWebUI-User-Role
//ChatID   string    X-OpenWebUI-Chat-Id
//
//IsTask bool        X-OpenWebUI-Task
//
//MessageID string    X-OpenWebUI-Message-Id
//ParentID  string    X-OpenWebUI-Parent-Message-Id

// LibreChat:
//Username  string    LIBRECHAT_USER_USERNAME
//UserID    string    LIBRECHAT_USER_ID
//UserEmail string    LIBRECHAT_USER_EMAIL
//
//UserRole string    LIBRECHAT_USER_ROLE
//ChatID   string    LIBRECHAT_BODY_CONVERSATIONID
//
//IsTask bool        requires packet capture verification
//
//MessageID string    LIBRECHAT_BODY_MESSAGEID
//ParentID  string    LIBRECHAT_BODY_PARENTMESSAGEID

var errText = map[configstore.FrontEndName]string{
	configstore.OpenWebui: `                
                "OpenWebUI request headers are missing required fields. Please check the following settings:"
                "1. Docker Compose: ENABLE_FORWARD_USER_INFO_HEADERS=true"
                "2. OpenWebUI custom forwarded headers:"
                "   X-OpenWebUI-Task: {{TASK}}"
                "   X-OpenWebUI-Message-Id: {{MESSAGE_ID}}"
                "   X-OpenWebUI-Parent-Message-Id: {{USER_MESSAGE_PARENT_ID}}"`,

	configstore.LibreChat: "LibreChat request headers are missing required fields",
}

type HeadersMeta struct {
	FrontEnd  configstore.FrontEndName
	UserID    string
	ChatID    string
	MessageID string
	ParentID  string
	IsTask    bool
}

func (h HeadersMeta) Validate() error {
	if h.UserID == "" || h.ChatID == "" || h.MessageID == "" {
		return errors.New(errText[h.FrontEnd])
	}

	return nil
}

type BuildMetaFunc func(http.Header) HeadersMeta

func BuildOpenWebuiMeta(header http.Header) HeadersMeta {
	isTask := header.Get("X-OpenWebUI-Task") != ""

	return HeadersMeta{
		FrontEnd:  configstore.OpenWebui,
		UserID:    header.Get("X-OpenWebui-User-Id"),
		ChatID:    header.Get("X-OpenWebui-Chat-Id"),
		MessageID: header.Get("X-OpenWebui-Message-Id"),
		ParentID:  header.Get("X-OpenWebUI-Parent-Message-Id"),
		IsTask:    isTask,
	}
}

func BuildLibreChatMeta(header http.Header) HeadersMeta {
	// LibreChat integration is not yet fully investigated; this serves as a placeholder.
	isTask := header.Get("X-Gateway-Task") != ""
	return HeadersMeta{
		FrontEnd:  configstore.LibreChat,
		UserID:    header.Get("X-Gateway-User-Id"),
		ChatID:    header.Get("X-Gateway-Chat-Id"),
		MessageID: header.Get("X-Gateway-Message-Id"),
		ParentID:  header.Get("X-Gateway-Parent-Id"),
		IsTask:    isTask,
	}

}

var Builders = map[configstore.FrontEndName]BuildMetaFunc{
	configstore.OpenWebui: BuildOpenWebuiMeta,
	configstore.LibreChat: BuildLibreChatMeta,
}
