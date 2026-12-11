package claudeConverter

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"io"
	"slices"
	"strings"
)

/*
本模块负责将 OpenAI Responses API 请求转换为 Claude Messages API 请求。

以 OpenAI Responses 协议作为统一输入基准，在保留原始请求语义的基础上，
尽可能实现异构协议能力的无损映射。

主要职责：
  1. 请求字段映射及中间态数据转换。
  2. 消息内容归一化，包括文本、图片及文件等内容块。
  3. Function Call、Function Call Output 与 Claude 工具协议的转换。
  4. Reasoning Effort、Thinking 及相关生成参数的映射。
  5. 通过双指针算法原地过滤无效消息，并聚合连续相同角色的消息。
  6. 根据 Gateway 配置补充默认参数，并执行必要的参数覆盖策略。
  7. 构建符合 Claude Messages API 协议的最终请求结构。

由于不同厂商在协议结构、状态管理及模型能力上存在客观差异，
本模块不保证所有协议能力均可实现完全无损的异构转换。
*/

type DataType struct {
	File  string `json:"file_data"`
	Image string `json:"image_url"`
}

type ClaudeMediaSourceItem struct {
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

func extraBase64(media string) (jsontext.Value, error) {
	before, after, found := strings.Cut(media, ",")

	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)

	if !found ||
		!strings.HasPrefix(before, "data:") ||
		!strings.HasSuffix(before, ";base64") ||
		after == "" {
		return nil, fmt.Errorf(`"data:%s" is Invalid`, before)
	}

	mediaType := strings.TrimSpace(
		strings.TrimSuffix(strings.TrimPrefix(before, "data:"), ";base64"),
	)

	if mediaType == "" {
		return nil, fmt.Errorf(`"data:%s" is Invalid`, before)
	}

	var mediaSource ClaudeMediaSourceItem
	mediaSource.Source.Type = "base64"
	mediaSource.Source.MediaType = mediaType
	mediaSource.Source.Data = after

	dataBytes, err := json.Marshal(mediaSource)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal ClaudeMediaSourceItem")
	}

	return dataBytes, nil

}

func mediaHelper(c *ContentItem) error {
	var data DataType
	if err := json.Unmarshal(c.Extra, &data); err != nil {
		return fmt.Errorf("VisonAndFileHelper unmarshal json data error: %v", err)
	}

	var media string

	switch c.Type {
	case "input_file":

		c.Type = "document"
		media = data.File

	case "input_image":
		c.Type = "image"
		media = data.Image
	default:
		return errors.New("VisonAndFileHelper json data is empty")
	}

	dataBytes, err := extraBase64(media)
	if err != nil {
		return fmt.Errorf("VisonAndFileHelper extraBase64 error: %v", err)
	}
	c.Extra = dataBytes

	return nil
}

type CacheConfig struct {
	Type string `json:"type"`
	TTL  string `json:"ttl"`
}
type ToolConfig struct {
	Type                   string `json:"type"`
	DisableParallelToolUse bool   `json:"disable_parallel_tool_use"`
}

type ToolToClaude map[string]jsontext.Value

type SnapToolToClaude ToolToClaude

func (t *ToolToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapToolToClaude)(t)); err != nil {
		return err
	}

	baseMap := *t
	inputSchema, ok := baseMap["parameters"]
	if !ok {
		return fmt.Errorf("claudeConverter tool does not have a 'parameters' property")
	}

	baseMap["input_schema"] = inputSchema
	delete(baseMap, "parameters")
	delete(baseMap, "type")

	return nil
}

type ContentItem struct {
	Type string `json:"type"`

	//Text 为Claude 字段,异构时承载纯text字段
	Text string `json:"text,omitzero"`

	Extra jsontext.Value `json:",embed"`
}

type SnapContentItem ContentItem

func (c *ContentItem) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapContentItem)(c)); err != nil {
		return fmt.Errorf("claudeConverter unmarshalling content item: %w", err)
	}

	switch c.Type {
	case "input_text", "output_text":
		c.Type = "text"
		c.Extra = nil

	case "input_image", "input_file":
		return mediaHelper(c)

	case "reasoning_text":
		// 仅允许解析，由外层 reasoning 分支覆盖。
		return nil

	default:
		return fmt.Errorf("claudeConverter content item type %s is not supported", c.Type)

	}

	return nil
}

type ContentItems []ContentItem

func (t *ContentItems) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case '"':
		token, err := dec.ReadToken()
		if err != nil {
			return fmt.Errorf("claudeConverter ContentItems cannot read token: %w", err)
		}

		*t = ContentItems{{
			Type: "text",
			Text: token.String(),
		}}
		return nil

	case '[':
		return errors.ErrUnsupported

	default:
		return fmt.Errorf("claudeConverter invalid JSON content item type %q", dec.PeekKind())

	}
}

type InputItemToClaude struct {
	IsSkip bool `json:"-"`

	Role string `json:"role"`

	Type    *string      `json:"type,omitzero"`
	Content ContentItems `json:"content,omitzero"`

	FuncExtra jsontext.Value `json:",embed"`
}

type SnapInputItemToClaude InputItemToClaude

func (item *InputItemToClaude) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapInputItemToClaude)(item)); err != nil {
		return fmt.Errorf("claudeConverter input_item_to_claude: %w", err)
	}

	if item.Type == nil {
		return errors.New("missing type field")
	}

	switch *item.Type {
	case "web_search_call":
		item.IsSkip = true

	case "reasoning":
		/*
					Claude Thinking Block 与 OpenAI Reasoning Item 的异构映射说明。

					一、协议结构差异
					OpenAI 的单个 Reasoning Item 可以包含多个 summary 元素，
					而 Claude 的单个 Thinking Block 使用 string 类型的 thinking 字段，
					并持有独立的 signature。

					Gateway 在响应转换阶段保持 Thinking Block 与 Reasoning Item
					一一对应，因此由 Gateway 转换产生的单个 Claude Reasoning Item，
					其 summary 数量只可能为 0 或 1。

					二、上游实际行为（2026-12-10，claude-haiku-5-5 抓包实测）
					在 adaptive thinking + summarized 模式下进行工具调用续接测试：

					1. thinking 为空字符串，signature 保持原样：请求成功。
					2. thinking 修改为任意测试文本，signature 保持原样：请求成功。
					3. thinking 字段完全缺失：HTTP 400，Field required。
					4. thinking 与 signature 均为空字符串：HTTP 400。
					5. 完全省略 Thinking Block：请求成功。

					上述实验表明，在本次测试场景中，thinking 字段必须存在，
					但服务端未强制校验可见摘要文本与原始 signature 的一致性。
					省略整个 Thinking Block 可以完成请求，但可能损失推理连续性。

					三、Gateway 转换策略
					1. encrypted_content 为空时，跳过整个 Reasoning Item，
					   避免向上游提交无效的 Thinking Block。
					2. summary 数量恰好为 1 时，还原其 text 至 thinking。
					3. summary 数量为 0 或大于 1 时，thinking 保持空字符串，
					   不进行截取、拼接或其他缺乏协议语义依据的转换。
					4. thinking 字段不得使用 omitempty 或 omitzero，
					   即使为空字符串，也必须参与 JSON 序列化。

					四、责任边界
					Gateway 仅保证自身产生的 Claude Thinking 数据在同一 Provider、
					同一工具调用轮次内的映射正确性，不保证跨 Provider 或跨模型
					迁移后的推理状态兼容性。

					summary 数量为 1 不代表该 Reasoning Item 一定来源于 Claude，
					encrypted_content 非空也不代表其内容一定是有效的 Claude signature。

					当前实现不额外查询数据库识别推理状态来源，也不维护独立的
					Thinking 状态存储，仅根据现有报文执行转换与必要的降级处理。

					以上容错行为来自特定模型及 API 实现的实际测试，
					不代表官方协议承诺，也不保证未来版本维持相同行为。

				    详细测试结果请见:
			        https://github.com/0xRightc/llm-api-payloads/blob/main/claude/thinking_roundtrip_validation.md
		*/
		var reasoning struct {
			Summary []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"summary"`
			EncryptedContent string `json:"encrypted_content"`
		}

		if err := json.Unmarshal(item.FuncExtra, &reasoning); err != nil {
			return fmt.Errorf("claudeConverter reasoning input_item_to_claude: %w", err)
		}

		if reasoning.EncryptedContent == "" {
			item.IsSkip = true
			return nil
		}

		var summaryToThinking string
		if len(reasoning.Summary) == 1 {
			summaryToThinking = reasoning.Summary[0].Text
		}

		dataBytes, err := json.Marshal(struct {
			Thinking  string `json:"thinking"`
			Signature string `json:"signature"`
		}{
			Thinking:  summaryToThinking,
			Signature: reasoning.EncryptedContent,
		})
		if err != nil {
			return fmt.Errorf("claudeConverter reasoning input_item_to_claude: %w", err)
		}

		content := ContentItems{{Type: "thinking", Extra: dataBytes}}

		item.Content = content

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "assistant"

	case "message":
		item.Type = nil
		item.FuncExtra = nil

		switch item.Role {
		case "user":
			if len(item.Content) == 0 ||
				slices.ContainsFunc(item.Content, func(c ContentItem) bool {
					return c.Type == "text" && c.Text == ""
				}) {
				return errors.New("invalid user content")
			}

		case "assistant":
			item.Content = slices.DeleteFunc(item.Content, func(item ContentItem) bool {
				if item.Type == "text" && item.Text == "" {
					return true
				}
				return false
			})

			if len(item.Content) == 0 {
				item.IsSkip = true
			}

		case "developer", "system":
			item.IsSkip = true

		default:
			return fmt.Errorf("unsupported role: %q", item.Role)

		}

	case "function_call":
		var baseFuncCall struct {
			CallID    string `json:"call_id"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCall); err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call): %w", err)
		}

		if baseFuncCall.CallID == "" || baseFuncCall.Name == "" || baseFuncCall.Arguments == "" {
			return fmt.Errorf("claudeConverter Context conversion: missing arguments for func_call ")
		}

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "assistant"

		args := jsontext.Value(baseFuncCall.Arguments)

		if !args.IsValid() || args.Kind() != '{' {
			return errors.New("invalid function arguments")
		}

		dataBytes, err := json.Marshal(struct {
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input jsontext.Value `json:"input"`
		}{
			ID:    baseFuncCall.CallID,
			Name:  baseFuncCall.Name,
			Input: args,
		})

		if err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude: %w, base_data: %q", err, baseFuncCall)
		}

		item.Content = ContentItems{{Type: "tool_use", Extra: dataBytes}}

	case "function_call_output":
		var baseFuncCallOutput struct {
			CallID string         `json:"call_id"`
			Output jsontext.Value `json:"output"`
		}

		if err := json.Unmarshal(item.FuncExtra, &baseFuncCallOutput); err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call_output): %w", err)
		}

		if !baseFuncCallOutput.Output.IsValid() || baseFuncCallOutput.Output.Kind() != '"' {
			return errors.New("invalid Output")
		}

		if baseFuncCallOutput.CallID == "" {
			return errors.New("missing tool result call_id")
		}

		item.FuncExtra = nil
		item.Type = nil
		item.Role = "user"

		dataBytes, err := json.Marshal(struct {
			UseID   string         `json:"tool_use_id"`
			Content jsontext.Value `json:"content"`
		}{
			UseID:   baseFuncCallOutput.CallID,
			Content: baseFuncCallOutput.Output,
		})

		if err != nil {
			return fmt.Errorf("claudeConverter input_item_to_claude(function_call_output): %w", err)
		}

		item.Content = ContentItems{{Type: "tool_result", Extra: dataBytes}}
	default:
		return fmt.Errorf("unknown type %q, item: %+v", *item.Type, *item)
	}

	return nil

}

type ResponsesReasoning struct {
	Effort  provider.EffortGear  `json:"effort,omitzero"`
	Summary provider.SummaryGear `json:"summary,omitzero"`
}
type SnapResponseReasoning ResponsesReasoning

func (c *ResponsesReasoning) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if kind := dec.PeekKind(); kind != '{' {
		return fmt.Errorf("reasoning config must be an object, got %v", kind)
	}

	if err := json.UnmarshalDecode(dec, (*SnapResponseReasoning)(c), provider.GearUnmarshalOptions(provider.Claude)); err != nil {
		return fmt.Errorf("claudeConverter response_reasoning: %w", err)
	}
	return nil
}

type ClaudeOutputConfig struct {
	Effort provider.EffortGear `json:"effort,omitzero"`
}

type ThinkingConfig struct {
	Type    string `json:"type,omitzero"`
	Display string `json:"display,omitzero"`
}

type ClaudeRequestDto struct {
	MaxTokens *uint64 `json:"max_tokens"`
	System    string  `json:"system"`
	Model     string  `json:"model"`
	Stream    bool    `json:"stream"`

	Tools []ToolToClaude `json:"tools"`

	// 中间态，Responses接口input 请求字段
	NativeInput []InputItemToClaude `json:"input,omitzero"`

	Messages []InputItemToClaude `json:"messages"`

	// 中间态 承载Responses接口effort响应字段
	NativeReasoning *ResponsesReasoning `json:"reasoning,omitzero"`

	// 自动断点缓存配置(5m,1h) 1.25x 2.25x
	CacheControl CacheConfig `json:"cache_control,omitzero"`

	// Claude Effort档位参数配置
	OutputConfig ClaudeOutputConfig `json:"output_config,omitzero"`
	// thinking 思维
	ThinkingConfig ThinkingConfig `json:"thinking,omitzero"`

	ToolChoice ToolConfig `json:"tool_choice"`
}

func (c *ClaudeRequestDto) coalesceMessages() {
	write := 0

	for read := range c.NativeInput {
		if c.NativeInput[read].IsSkip {
			continue
		}

		if write > 0 &&
			c.NativeInput[write-1].Role == c.NativeInput[read].Role {
			c.NativeInput[write-1].Content = append(
				c.NativeInput[write-1].Content,
				c.NativeInput[read].Content...,
			)

			continue

		}

		c.NativeInput[write] = c.NativeInput[read]
		write++
	}

	clear(c.NativeInput[write:])
	c.Messages = c.NativeInput[:write]
	c.NativeInput = nil

}

type SnapCladeRequestDto ClaudeRequestDto

func (c *ClaudeRequestDto) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*SnapCladeRequestDto)(c),
		provider.GearUnmarshalOptions(provider.Claude)); err != nil {

		return fmt.Errorf("claudeConverter claude_request_dto: %w", err)
	}

	if c.NativeReasoning == nil {
		return nil
	}

	c.OutputConfig = ClaudeOutputConfig{
		Effort: c.NativeReasoning.Effort,
	}
	if c.NativeReasoning.Summary != "" {
		c.ThinkingConfig = ThinkingConfig{
			Type:    "adaptive",
			Display: "summarized",
		}
	}
	c.NativeReasoning = nil

	return nil
}

func NewClaudeRequestDto(body io.ReadCloser, pCfg configstore.ProviderConfig) (ClaudeRequestDto, error) {
	var claudeSchema ClaudeRequestDto
	if err := json.UnmarshalRead(body, &claudeSchema); err != nil {
		return claudeSchema, fmt.Errorf("claudeConverter claude_request_dto: %w", err)
	}

	if claudeSchema.MaxTokens == nil {
		claudeSchema.MaxTokens = pCfg.MaxOutputTokens
	}

	claudeSchema.System = schemas.SystemPrompt
	claudeSchema.ToolChoice = ToolConfig{
		Type:                   "auto",
		DisableParallelToolUse: false,
	}

	claudeSchema.CacheControl = CacheConfig{}

	if pCfg.CacheControl != "" {
		claudeSchema.CacheControl = CacheConfig{
			Type: "ephemeral",
			TTL:  string(pCfg.CacheControl),
		}
	}

	claudeSchema.coalesceMessages()

	return claudeSchema, nil
}
