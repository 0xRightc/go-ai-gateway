package dbtables

import (
	"go-ai-gateway/internal/provider"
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
}

func (*UserUsage) TableName() string {
	return "user_usage"
}

type ChatRecord struct {
	TablesMetrics

	Provider    provider.Name `gorm:"column:provider"`
	TotalTokens int64         `gorm:"column:total_tokens"`

	Parameters map[string]any `gorm:"column:parameters;serializer:json"`
	// Parameters 存储不同 Provider 的会话续接状态，序列化为 JSON。
	//
	// OpenAI:
	//   {"resp_id": "resp_xxx"}
	//
	// Gemini:
	//   {"interaction_id": "xxx"}
	//
	// 注意：
	//   1. Key 属于数据库存储协议，修改时必须同步更新读写逻辑。
	//   2. 读取 map[string]any 时需要进行类型断言。
	//   3. 不同 Provider 的状态字段不可混用。
}

func (*ChatRecord) TableName() string {
	return "chat_record"
}

type PersistData struct {
	Usage  *UserUsage
	Record *ChatRecord
}
