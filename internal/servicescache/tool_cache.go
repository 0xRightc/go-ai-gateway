package servicescache

import (
	"context"
	"fmt"
	"go-ai-gateway/internal/services/toolcalls"
	"log/slog"
	"sync"
	"time"
)

type toolCacheEntry struct {
	toolCache sync.Map
}

var toolCache toolCacheEntry

func clearExpiredToolCache() {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("toolCache panic", "panic", p)
		}
	}()
	toolCache.toolCache.Range(func(key, value any) bool {
		state, ok := value.(toolcalls.ToolCallState)
		if !ok {
			slog.Error("unexpected value type stored in toolCache", "type", fmt.Sprintf("%T", value))
			toolCache.toolCache.Delete(key)
			return true
		}

		if !time.Now().Before(state.ExpiresAt) {
			toolCache.toolCache.Delete(key)
		}

		return true

	})
}

func StartClearUpToolCache(ctx context.Context) {
	ticker := time.NewTicker(360 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return

		case <-ticker.C:
			clearExpiredToolCache()
		}
	}
}

func SetToolCache(state toolcalls.ToolCallState) {
	state.ExpiresAt = time.Now().Add(360 * time.Second)
	toolCache.toolCache.Store(state.MessageID, state)
}

func GetToolCache(parentID string) *toolcalls.ToolCallState {
	value, ok := toolCache.toolCache.LoadAndDelete(parentID)
	if !ok {
		return nil
	}

	state, ok := value.(toolcalls.ToolCallState)
	if !ok {
		slog.Error("unexpected value type stored in toolCache", "type", fmt.Sprintf("%T", value))
		return nil
	}

	if !time.Now().Before(state.ExpiresAt) {
		return nil
	}

	return &state

}
