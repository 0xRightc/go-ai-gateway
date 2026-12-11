package geminiConverter

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"time"
)

func buildHexID(prefix string) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

type GeminiUsage struct {
	TotalTokens       int64 `json:"total_tokens"`
	TotalInputTokens  int64 `json:"total_input_tokens"`
	TotalOutputTokens int64 `json:"total_output_tokens"`
	TotalCachedTokens int64 `json:"total_cached_tokens"`

	RawPromptTokens int64 `json:"raw_prompt_token"`
}

func (u GeminiUsage) MarshalJSONTo(enc *jsontext.Encoder) error {
	return json.MarshalEncode(enc, struct {
		InputTokens        int64 `json:"input_tokens"`
		OutputTokens       int64 `json:"output_tokens"`
		TotalTokens        int64 `json:"total_tokens"`
		InputTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}{
		InputTokens:  u.TotalInputTokens,
		OutputTokens: u.TotalOutputTokens,
		TotalTokens:  u.TotalTokens,
		InputTokensDetails: struct {
			CachedTokens int64 `json:"cached_tokens"`
		}{CachedTokens: u.TotalCachedTokens},
	})
}

type GeminiStep struct {
	IsSkip bool           `json:"-"`
	Type   string         `json:"type"`
	Extra  jsontext.Value `json:",embed"`
}

type SnapGeminiStep GeminiStep

type ContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`

	Extra jsontext.Value `json:",embed"`
}

type SnapContentItem ContentItem

// Gemini docs验证当前协议版本仅观察到，
// response响应，steps下的item内部的content array
// 当前仅有Text 类型, 此处保留扩展性

func (c *ContentItem) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapContentItem)(c)); err != nil {
		return err
	}
	switch c.Type {
	case "text":
		c.Type = "output_text"

		dataBytes, err := json.Marshal(struct {
			Annotations []any `json:"annotations"`
			Logprobs    []any `json:"logprobs"`
		}{
			Annotations: []any{},
			Logprobs:    []any{},
		})
		if err != nil {
			return err
		}

		c.Extra = dataBytes

	default:
		slog.Error("Gemini unknown content type", "type", c.Type)
		return fmt.Errorf("unknown content type: %s", c.Type)
	}

	return nil
}

type GeminiFuncCall struct {
	ID        string         `json:"id"`
	Signature string         `json:"signature"`
	Name      string         `json:"name"`
	Arguments jsontext.Value `json:"arguments"`
}

func (step *GeminiStep) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapGeminiStep)(step)); err != nil {
		return err
	}

	if step.Type == "" {
		return fmt.Errorf("step type is required")
	}

	switch step.Type {
	// 需要跳过的thinking block,目前经过观察Gemini仅在原生工具call下返回一个对应call的思维加密
	// Result未见加密，此为个人观察,不代表Gemini协议是该行为,不代表未来也不会出现变体
	case "google_search_call", "google_search_result":
		step.IsSkip = true

	case "model_output":
		step.Type = "message"
		var rawMsg struct {
			Content []ContentItem `json:"content"`
		}

		if err := json.Unmarshal(step.Extra, &rawMsg); err != nil {
			return err
		}
		msgID := buildHexID("msg_")

		dataBytes, err := json.Marshal(struct {
			ID      string        `json:"id"`
			Status  string        `json:"status"`
			Phase   string        `json:"phase"`
			Content []ContentItem `json:"content"`
			Role    string        `json:"role"`
		}{
			ID:      msgID,
			Status:  "completed",
			Phase:   "final_answer",
			Role:    "assistant",
			Content: rawMsg.Content,
		})
		if err != nil {
			return err
		}

		step.Extra = dataBytes

	case "function_call":
		step.Type = "function_call"

		var rawFuncCall GeminiFuncCall
		if err := json.Unmarshal(step.Extra, &rawFuncCall); err != nil {
			return err
		}

		FcID := buildHexID("fc_")

		dataBytes, err := json.Marshal(struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			Arguments string `json:"arguments"`
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
		}{
			ID:        FcID,
			Status:    "completed",
			Arguments: string(rawFuncCall.Arguments),
			CallID:    rawFuncCall.ID,
			Name:      rawFuncCall.Name,
		})

		if err != nil {
			return err
		}

		step.Extra = dataBytes

	case "thought":
		step.IsSkip = true
		// 预留方案：借用 OpenAI Responses 的 reasoning.encrypted_content
		// 作为 Gemini thought.signature 的不透明状态传输载体。
		//
		// 此方案仅用于尝试通过 OpenWebUI 保存并回传 Gemini 推理签名，
		// 不代表两种字段在协议语义上等价，也不能直接跨 Provider 使用。
		//
		// 当前实测 OpenWebUI 不会在后续请求中回传 reasoning Item，
		// 因此暂不启用，统一跳过 Gemini thought。
		//
		// 未来若客户端支持完整回传，需增加 Provider 标识、
		// 签名恢复与隔离校验后，才能考虑启用。

		//step.Type = "reasoning"
		//
		//var rawStep struct {
		//	Signature string `json:"signature"`
		//}
		//
		//if err := json.Unmarshal(step.Extra, &rawStep); err != nil {
		//	return err
		//}
		//
		//rs := buildHexID("rs_")
		//
		//stepBytes, err := json.Marshal(struct {
		//	ID               string `json:"id"`
		//	Content          []any  `json:"content"`
		//	EncryptedContent string `json:"encrypted_content"`
		//	Summary          []any  `json:"summary"`
		//}{
		//	ID:               rs,
		//	Content:          []any{},
		//	Summary:          []any{},
		//	EncryptedContent: rawStep.Signature,
		//})
		//
		//if err != nil {
		//	return err
		//}
		//
		//step.Extra = stepBytes

	default:
		slog.Error("Gemini 未定义类型穿透", "type", step.Type)
		return fmt.Errorf("unknown step type %s", step.Type)
	}

	return nil
}

type GeminiNativeResponse struct {
	ID    string       `json:"id"`
	Usage GeminiUsage  `json:"usage"`
	Model string       `json:"model"`
	Steps []GeminiStep `json:"steps"`
}

func (g GeminiNativeResponse) MarshalJSONTo(enc *jsontext.Encoder) error {
	NowTime := time.Now().Unix()

	g.Steps = slices.DeleteFunc(g.Steps, func(item GeminiStep) bool {
		return item.IsSkip
	})

	return json.MarshalEncode(enc, struct {
		ID        string       `json:"id"`
		CreatedAt int64        `json:"created_at"`
		Usage     GeminiUsage  `json:"usage"`
		Model     string       `json:"model"`
		Output    []GeminiStep `json:"output"`
	}{
		ID:        g.ID,
		CreatedAt: NowTime,
		Usage:     g.Usage,
		Model:     g.Model,
		Output:    g.Steps,
	})
}

func NonStreamConverter(resp io.ReadCloser) ([]byte, error) {
	geminiResp := GeminiNativeResponse{}

	if err := json.UnmarshalRead(resp, &geminiResp); err != nil {
		return nil, err
	}

	return json.Marshal(geminiResp)
}
