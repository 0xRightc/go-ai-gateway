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
//IsTask bool        需抓包验证
//
//MessageID string    LIBRECHAT_BODY_MESSAGEID
//ParentID  string    LIBRECHAT_BODY_PARENTMESSAGEID

var errText = map[configstore.FrontEndName]string{
	configstore.OpenWebui: `                
                "OpenWebUI 请求头缺失关键字段，请检查以下配置："
                "1. Docker Compose：ENABLE_FORWARD_USER_INFO_HEADERS=true"
                "2. OpenWebUI 自定义转发请求头："
                "   X-OpenWebUI-Task: {{TASK}}"
                "   X-OpenWebUI-Message-Id: {{MESSAGE_ID}}"
                "   X-OpenWebUI-Parent-Message-Id: {{USER_MESSAGE_PARENT_ID}}"`,

	configstore.LibreChat: "占位",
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
	// LibreChat 未彻底研究，此处仅起到占位得作用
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
