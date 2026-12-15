package claudeconv

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
)

type StopReasonToStatus string

func (s StopReasonToStatus) ToResponsesStatus() (string, jsontext.Value, error) {
	switch s {
	case "end_turn", "stop_sequence", "tool_use":
		return "completed", jsontext.Value(`null`), nil

	case "max_tokens", "model_context_window_exceeded":
		return "incomplete", jsontext.Value(`{"reason": "max_output_tokens"}`), nil

	case "refusal":
		return "incomplete", jsontext.Value(`{"reason": "content_filter"}`), nil

	case "pause_turn":
		return "", nil, fmt.Errorf("claude: unsupported pause_turn")

	default:
		return "", nil, fmt.Errorf(`claude: unknown stop_reason_to_status: "%s"`, s)
	}
}

func buildHexID(prefix string) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

type ClaudeUsage struct {
	InputTokens          int64 `json:"input_tokens"`
	OutputTokens         int64 `json:"output_tokens"`
	CacheCreationTokens  int64 `json:"cache_creation_input_tokens"`
	CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
}

type UsageToResponses struct {
	InputTokens        int64 `json:"input_tokens"`
	OutputTokens       int64 `json:"output_tokens"`
	TotalTokens        int64 `json:"total_tokens"`
	InputTokensDetails struct {
		CacheWriteTokens int64 `json:"cache_write_tokens"`
		CachedTokens     int64 `json:"cached_tokens"`
	} `json:"input_tokens_details"`
}

func (u *ClaudeUsage) MarshalJSONTo(enc *jsontext.Encoder) error {
	// OpenAI reports total input tokens directly, whereas Claude separates cache creation and read tokens.
	inputTokens := u.InputTokens + u.CacheCreationTokens + u.CacheReadInputTokens

	usageSchema := UsageToResponses{
		InputTokens:  inputTokens,
		OutputTokens: u.OutputTokens,
		TotalTokens:  inputTokens + u.OutputTokens,
	}
	usageSchema.InputTokensDetails.CachedTokens = u.CacheReadInputTokens
	usageSchema.InputTokensDetails.CacheWriteTokens = u.CacheCreationTokens

	if err := json.MarshalEncode(enc, usageSchema); err != nil {
		return fmt.Errorf("claude_nonStream: unable to marshal ClaudeUsage: %w", err)
	}
	return nil
}

type ClaudeToResponses struct {
	ID                 string         `json:"id"`
	Object             string         `json:"object"`
	CreatedAt          int64          `json:"created_at"`
	Status             string         `json:"status"`
	IncompletedDetails jsontext.Value `json:"incomplete_details"`
	Model              string         `json:"model"`
	Usage              ClaudeUsage    `json:"usage"`
}

type NonStreamClaudeCompleted struct {
	ClaudeToResponses
	Output ClaudeContents `json:"output"`
}
