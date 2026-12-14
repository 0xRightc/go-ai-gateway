package servicescache

import (
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/provider"
	"sync"
	"time"
)

type ParentState struct {
	ExpiresAt time.Time
	Provider  provider.Name
}

type ParentKey struct {
	ChatID string
	UserID string
}

var parentCache sync.Map

func SetParentProviderCache(headerMeta frontend.HeadersMeta, provider provider.Name) {
	key := ParentKey{ChatID: headerMeta.ChatID, UserID: headerMeta.UserID}
	state := ParentState{
		ExpiresAt: time.Now().Add(2 * time.Hour),
		Provider:  provider,
	}
	parentCache.Store(key, state)
}
