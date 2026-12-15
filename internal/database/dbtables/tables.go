package dbtables

import (
	"cmp"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
)

type TablesMetrics struct {
	ID     uint
	UserID string `gorm:"column:user_id;index"`
	ChatID string `gorm:"column:chat_id;index"`

	Model     string `gorm:"column:model"`
	CreatedAt int64  `gorm:"column:created_at;autoCreateTime"`
}

type UserUsage struct {
	TablesMetrics

	InputTokens  int64 `gorm:"column:input_tokens"`
	OutputTokens int64 `gorm:"column:output_tokens"`
	TotalTokens  int64 `gorm:"column:total_tokens"`
	CachedTokens int64 `gorm:"column:cached_tokens;not null;default:0"`
}

func (*UserUsage) TableName() string {
	return "user_usage"
}

type ChatRecord struct {
	TablesMetrics

	Provider    provider.Name `gorm:"column:provider"`
	TotalTokens int64         `gorm:"column:total_tokens"`

	Parameters map[string]any `gorm:"column:parameters;serializer:json"`
	// Parameters stores provider-specific conversation continuation state serialized as JSON.
	//
	// OpenAI:
	//   {"resp_id": "resp_xxx"}
	//
	// Gemini:
	//   {"interaction_id": "xxx"}
	//
	// Notes:
	//   1. Keys are part of the database storage contract; update both read and write logic together when changing them.
	//   2. Type assertions are required when reading from map[string]any.
	//   3. Do not mix state fields across different providers.
}

func (*ChatRecord) TableName() string {
	return "chat_record"
}

type PersistData struct {
	Usage  *UserUsage
	Record *ChatRecord
}

func BuilderPersistData(
	header frontend.HeadersMeta,
	providerName provider.Name,
	response schemas.ResponseCompleted,
	parameters map[string]any) PersistData {

	persistData := PersistData{
		Usage: &UserUsage{
			UserID:       header.UserID,
			ChatID:       header.ChatID,
			Model:        cmp.Or(response.Response.Model, "unknown"),
			InputTokens:  response.Response.Usage.InputTokens,
			OutputTokens: response.Response.Usage.OutputTokens,
			TotalTokens:  response.Response.Usage.TotalTokens,
			CachedTokens: response.Response.Usage.InputTokensDetails.CachedTokens,
		},
	}

	if parameters != nil {
		persistData.Record = &ChatRecord{
			ChatID:      header.ChatID,
			UserID:      header.UserID,
			Provider:    providerName,
			Model:       cmp.Or(response.Response.Model, "unknown"),
			TotalTokens: response.Response.Usage.TotalTokens,
			Parameters:  parameters,
		}
	}

	return persistData
}
