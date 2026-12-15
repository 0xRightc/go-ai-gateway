package claudeconv

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"io"
	"time"
)

type ClaudeContentItem struct {
	Type  string         `json:"type"`
	Extra jsontext.Value `json:",embed"`
}

type ClaudeThinking struct {
	Thinking  string `json:"thinking"`
	Signature string `json:"signature"`
}

func (c ClaudeThinking) MarshalJSONTo(enc *jsontext.Encoder) error {
	if c.Signature == "" {
		return fmt.Errorf("claude_nonStream: no signature")
	}

	id := buildHexID("rs_")

	toReasoning := struct {
		ID               string `json:"id"`
		Content          []any  `json:"content"`
		EncryptedContent string `json:"encrypted_content"`
		Summary          []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"summary"`
	}{
		ID:               id,
		Content:          []any{},
		EncryptedContent: c.Signature,
		Summary: []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{
			{
				Type: "summary_text",
				Text: c.Thinking,
			},
		},
	}

	if c.Thinking == "" {
		toReasoning.Summary = toReasoning.Summary[:0]
	}

	if err := json.MarshalEncode(enc, toReasoning); err != nil {
		return fmt.Errorf("claude_nonStream: unable to marshal ClaudeContentItem: %w", err)
	}

	return nil
}

type ClaudeToolUse struct {
	CallID string         `json:"id"`
	Name   string         `json:"name"`
	Input  jsontext.Value `json:"input"`

	// No equivalent field in OpenAI Responses; safe to omit in Claude request round-trips.
	//Caller jsontext.Value `json:"caller"`
}

func (c ClaudeToolUse) MarshalJSONTo(enc *jsontext.Encoder) error {
	if c.CallID == "" {
		return fmt.Errorf("claude_nonStream: no call_id")
	}

	if c.Name == "" {
		return fmt.Errorf("claude_nonStream: no tool name")
	}

	if !c.Input.IsValid() || c.Input.Kind() != '{' {
		return fmt.Errorf("claude_nonStream: tool use invalid input")
	}

	id := buildHexID("fc_")

	funcCall := struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		Arguments string `json:"arguments"`
		CallID    string `json:"call_id"`
	}{
		ID:        id,
		Name:      c.Name,
		Status:    "completed",
		CallID:    c.CallID,
		Arguments: c.Input.String(),
	}

	if err := json.MarshalEncode(enc, funcCall); err != nil {
		return fmt.Errorf("claude_nonStream: unable to marshal ClaudeToolUse: %w", err)
	}
	return nil
}

type MessageContent struct {
	Annotations []any  `json:"annotations"`
	Logprobs    []any  `json:"logprobs"`
	Text        string `json:"text"`
	Type        string `json:"type"`
}
type ClaudeTextToMessage struct {
	Content []MessageContent `json:"content"`
	Id      string           `json:"id"`

	// Phase is omitted here and evaluated separately for SSE event mapping.
	//Phase   string           `json:"phase"`
	Role   string `json:"role"`
	Status string `json:"status"`
}

type rawClaudeContentItem ClaudeContentItem

func (c *ClaudeContentItem) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*rawClaudeContentItem)(c)); err != nil {
		return fmt.Errorf("claude_nonStream: unable to unmarshal ClaudeContentItem: %w", err)
	}

	switch c.Type {
	case "server_tool_use":
		return fmt.Errorf("claude_nonStream: Does not support any Claude native tool")

	case "thinking":
		c.Type = "reasoning"
		var schema ClaudeThinking
		if err := json.Unmarshal(c.Extra, &schema); err != nil {
			return fmt.Errorf("claude_nonStream: unable to unmarshal ClaudeThinking: %w", err)
		}

		dataBytes, err := json.Marshal(schema)
		if err != nil {
			return err
		}

		c.Extra = dataBytes

	case "tool_use":
		c.Type = "function_call"
		var schema ClaudeToolUse
		if err := json.Unmarshal(c.Extra, &schema); err != nil {
			return fmt.Errorf("claude_nonStream: unable to unmarshal ClaudeToolUse: %w", err)
		}
		dataBytes, err := json.Marshal(schema)
		if err != nil {
			return err
		}
		c.Extra = dataBytes

	case "text":
		c.Type = "message"
		var claudeText struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(c.Extra, &claudeText); err != nil {
			return fmt.Errorf("claude_nonStream: unable to unmarshal ClaudeText: %w", err)
		}

		msgID := buildHexID("msg_")

		toResponseMessage := ClaudeTextToMessage{
			Content: []MessageContent{
				{
					Text:        claudeText.Text,
					Type:        "output_text",
					Annotations: []any{},
					Logprobs:    []any{},
				},
			},
			Id: msgID,
			//Phase:  "final_answer",
			Role:   "assistant",
			Status: "completed",
		}

		dataBytes, err := json.Marshal(toResponseMessage)
		if err != nil {
			return fmt.Errorf("claude_nonStream: unable to marshal ClaudeTextToMessage: %w", err)
		}
		c.Extra = dataBytes

	default:
		return fmt.Errorf("claude_nonStream: Unknown ClaudeContentItem type: %s", c.Type)
	}

	return nil
}

type ClaudeContents []ClaudeContentItem

type NativeClaudeNonStream struct {
	Model      string             `json:"model"`
	ID         string             `json:"id"`
	Type       string             `json:"type"`
	Role       string             `json:"role"`
	StopReason StopReasonToStatus `json:"stop_reason"`
	Content    ClaudeContents     `json:"content"`
	Usage      ClaudeUsage        `json:"usage"`
}

func (c NativeClaudeNonStream) MarshalJSONTo(enc *jsontext.Encoder) error {
	createdAt := time.Now().Unix()
	status, inCompleted, err := c.StopReason.ToResponsesStatus()
	if err != nil {
		return err
	}

	schema := NonStreamClaudeCompleted{
		Model:              c.Model,
		ID:                 c.ID,
		Object:             "response",
		Status:             status,
		IncompletedDetails: inCompleted,
		CreatedAt:          createdAt,
		Usage:              c.Usage,
		Output:             c.Content,
	}
	if err := json.MarshalEncode(enc, schema); err != nil {
		return fmt.Errorf("claude_nonStream: unable to marshal ClaudeNonStream: %w", err)
	}
	return nil
}

func NonStreamConverter(body io.ReadCloser) ([]byte, error) {
	var schema NativeClaudeNonStream
	if err := json.UnmarshalRead(body, &schema); err != nil {
		return nil, fmt.Errorf("claude_nonStream: unable to unmarshal ClaudeNonStream: %w", err)
	}

	return json.Marshal(schema)
}
