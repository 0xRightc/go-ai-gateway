package geminiconv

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

// Per Gemini docs and observed responses, step content arrays currently contain
// only text items; structured as a switch to preserve extensibility.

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
	// Skip native search steps; observed captures only include encrypted thoughts on
	// native tool calls (not results), though future protocol variants may differ.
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
		// Reserved approach: carry Gemini thought.signature inside OpenAI Responses
		// reasoning.encrypted_content as an opaque transport container.
		//
		// This is solely for attempting to preserve Gemini thought signatures across
		// OpenWebUI round-trips; the fields are not semantically equivalent and cannot
		// be reused across providers.
		//
		// Because OpenWebUI does not currently round-trip reasoning items on follow-up
		// requests, Gemini thought steps are skipped for now. Revisit only once clients
		// support full round-tripping with provider tagging and isolation validation.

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
		slog.Error("undefined Gemini step type encountered", "type", step.Type)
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
