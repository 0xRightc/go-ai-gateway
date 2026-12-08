package geminiConverter

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"log/slog"
	"strings"
)

/*
Package buildBody(Converter) 负责将 OpenAI Responses 协议转换为 Gemini Interactions 协议。

本模块以最大程度保留原始协议的功能与语义为目标，
在目标协议允许的范围内进行映射与适配。

由于两者在数据结构、功能支持及交互机制上存在客观差异，
本模块不保证协议间的完全等价，也不对目标协议不支持的能力进行强行兼容。

- GateWay 对于Input协议字段仅接收Array,不接受纯字符串形式,
  disable：
   - input: "hello"

- input内部Item接受content:string,这是Gateway规则,非Provider规则

*/

type GeminiVisionStruct struct {
	Data     string `json:"data"`
	MimeType string `json:"mime_type"`
}

type ResponseNativeVisonItem struct {
	ImageUrl string `json:"image_url"`
	FileData string `json:"file_data"`
}

func ParseBase64Data(data string) (jsontext.Value, error) {
	var GeminiVisionItem GeminiVisionStruct

	before, after, found := strings.Cut(data, ",")
	before = strings.TrimSpace(before)
	after = strings.TrimSpace(after)

	if !found || !strings.HasPrefix(before, "data:") ||
		!strings.HasSuffix(before, ";base64") {
		return nil, fmt.Errorf("invalid base64 data")
	}

	mimeType := strings.TrimPrefix(strings.TrimSuffix(before, ";base64"), "data:")
	GeminiVisionItem.MimeType = mimeType
	GeminiVisionItem.Data = after

	if mimeType == "" || after == "" {
		return nil, errors.New("empty MIME type or media data")
	}

	dataBytes, err := json.Marshal(GeminiVisionItem)
	if err != nil {
		return nil, err
	}

	return dataBytes, nil
}

func ResponseVisionToGemini(c *ItemContentToGemini) error {
	var ResponseNative ResponseNativeVisonItem
	if err := json.Unmarshal(c.Extra, &ResponseNative); err != nil {
		return fmt.Errorf("unmarshal response to Gemini native vison item fail, %w", err)
	}

	var (
		data jsontext.Value
		err  error
	)

	switch c.Type {
	case "input_file":
		c.Type = "document"
		data, err = ParseBase64Data(ResponseNative.FileData)

	case "input_image":
		c.Type = "image"
		data, err = ParseBase64Data(ResponseNative.ImageUrl)

	default:
		return fmt.Errorf("unknown type %q", c.Type)

	}

	if err != nil {
		return fmt.Errorf("unmarshal response to Gemini file fail, %w", err)
	}
	c.Extra = data
	return nil
}

type GenerationConfigs struct {
	ToolChoice        string `json:"tool_choice"`
	ThinkingLevel     string `json:"thinking_level,omitzero"`
	ThinkingSummaries string `json:"thinking_summaries,omitzero"`
}

type ToolToGemini map[string]jsontext.Value

type ItemContentToGemini struct {
	Type        string          `json:"type"`
	Annotations *jsontext.Value `json:"annotations,omitzero"`
	Extra       jsontext.Value  `json:",embed"`
}

type SnapItemContentToGemini ItemContentToGemini

func (c *ItemContentToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	// 本转换器仅处理 OpenAI Responses 输入侧的文本与图像内容。
	// Gemini Interactions 虽支持更丰富的多模态输入，但这些能力属于目标协议的独立扩展，
	// 不在当前协议转换策略的适配范围内。
	if err := json.UnmarshalDecode(dec, (*SnapItemContentToGemini)(c)); err != nil {
		return err
	}

	switch c.Type {
	case "input_text", "output_text":
		c.Type = "text"
		// 此处保留扩展,Annotations字段有大量无法映射的内容,如web_search虽然结构体完全一致
		// 但是索引单位index,openAI与Gemini是两个坐标系
		if c.Annotations != nil {
			c.Annotations = nil
		}

	case "input_file", "input_image":
		return ResponseVisionToGemini(c)

	default:
		return fmt.Errorf("unsupported OpenAI content type: %q", c.Type)
	}
	return nil
}

type MessageContentToGemini []ItemContentToGemini

type InputItemToGemini struct {
	IsSkip bool   `json:"-"`
	Type   string `json:"type"`

	// name字段在Gemini部分文档中标注为options而非required,实测该字段缺失
	// Gemini后端会直接报错
	Name *string `json:"name,omitzero"`

	// CallID 用于跨 Item 工具调用关联。
	// function_call 完成历史关联后清除此字段，
	// function_result 保留此字段并参与最终序列化。
	CallID *string `json:"call_id,omitzero"`

	Role    *string                `json:"role,omitzero"`
	Content MessageContentToGemini `json:"content,omitempty"`

	FuncExtra *jsontext.Value `json:",embed"`
}

func (m *MessageContentToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	// Gemini同样支持content为string的情况,此处进行强转,为Gateway行为
	case '"':
		var s string
		if err := json.UnmarshalDecode(dec, &s); err != nil {
			return err
		}

		extra, err := json.Marshal(struct {
			Text string `json:"text"`
		}{
			Text: s,
		})
		if err != nil {
			return err
		}

		*m = MessageContentToGemini{{
			Type:  "text",
			Extra: extra,
		},
		}
		return nil

	case '[':
		var rawContent []ItemContentToGemini

		if err := json.UnmarshalDecode(dec, &rawContent); err != nil {
			return err
		}

		*m = rawContent

	default:
		return fmt.Errorf("unsupported message content kind: %q", dec.PeekKind())
	}

	return nil
}

type SnapInputItemToGemini InputItemToGemini

func (item *InputItemToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*SnapInputItemToGemini)(item)); err != nil {
		return err
	}

	if item.Type == "" {
		return errors.New("missing type field")
	}
	switch item.Type {
	case "web_search_call", "reasoning":
		item.IsSkip = true

	case "message":
		if item.Role == nil {
			return errors.New("OpenAI message missing role")
		}
		if item.FuncExtra != nil {
			slog.Error("Unexpected FuncExtra in a non-function item", "item", item)
			return errors.New("unexpected extra fields in OpenAI message")
		}

		switch *item.Role {
		// Gemini Interactions 不支持 input 级别的 system/developer 指令。
		// 由于迁移至顶层 system_instruction 无法保证历史指令语义一致，
		// 当前暂不支持此类消息，直接跳过。
		case "system", "developer":
			item.IsSkip = true

		case "user":
			item.Type = "user_input"

		case "assistant":
			item.Type = "model_output"

		default:
			return errors.New(fmt.Sprintf("unknown role %s", *item.Role))
		}

		item.Role = nil

	case "function_call":
		/*
			Gemini Interactions Function Call 协议差异：

			1. 流式 step.delta / arguments_delta：
			   arguments 为 JSON string，承载 JSON 参数文本片段。

			2. 非流式 function_call：
			   arguments 为 JSON object。

			3. 无状态历史回传 function_call：
			   arguments 必须恢复为 JSON object，不能直接传 JSON string。
			   (what fucking are you doing？ Gemini, Why? Why? Why?)

			注意：
			OpenAI Responses 的 function_call.arguments 始终为 JSON string。
			因此从 OpenAI 历史转换到 Gemini 时，必须将 arguments
			字符串内容解析为 JSON 对象，不能直接使用 string 或二次 Marshal。

			该规则只针对 function_call.arguments，
			不要与 function_result 的 result/text 字段混淆。
		*/
		item.Content = nil
		if item.FuncExtra == nil {
			return errors.New("missing function extra field")
		}
		var rawCall struct {
			// 该ID为FC_ID,Gemini无该字段
			ID string `json:"id"`

			Arguments string `json:"arguments"`
		}

		if err := json.Unmarshal(*item.FuncExtra, &rawCall); err != nil {
			return err
		}

		if item.CallID == nil || *item.CallID == "" {
			return fmt.Errorf(" Gemini missing call ID field")
		}

		args := jsontext.Value(rawCall.Arguments)
		if !args.IsValid() || args.Kind() != '{' {
			return errors.New("invalid arguments")
		}

		dataBytes, err := json.Marshal(struct {
			ID        string         `json:"id"`
			Arguments jsontext.Value `json:"arguments"`
		}{
			// func_call下Gemini该字段为ID

			ID:        *item.CallID,
			Arguments: args,
		})
		if err != nil {
			return err
		}

		*item.FuncExtra = dataBytes

	case "function_call_output":
		item.Content = nil
		if item.FuncExtra == nil {
			return errors.New("missing function extra field")
		}
		item.Type = "function_result"

		var rawCallOutput struct {
			Output string `json:"output"`
		}

		if item.CallID == nil || *item.CallID == "" {
			return fmt.Errorf(" Gemini missing call ID field")
		}

		if err := json.Unmarshal(*item.FuncExtra, &rawCallOutput); err != nil {
			return err
		}

		// OpenAI function_call_output 与 Gemini function_result 的结果结构不同。
		// 当前仅支持 OpenAI output 为字符串的情况，
		// 将其映射为 Gemini result 中的单个 text 内容项。
		// 暂不处理 output 为内容项数组的情况，避免未经验证的多模态映射。
		dataBytes, err := json.Marshal(struct {
			//  Name string json:"name"
			//  尽管 function_result.name 在文档中标注为可选，
			//  但 Gemini 在无状态和有状态交互中都会拒绝缺少该字段的请求。
			//  已于 2026-11-24 直接针对原生 API 验证。

			Result []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"result"`
		}{
			Result: []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{
				{
					Type: "text",
					Text: rawCallOutput.Output,
				},
			},
		})
		if err != nil {
			return err
		}

		*item.FuncExtra = dataBytes

	default:
		return errors.New(" field Gemini invalid item type field")
	}

	return nil
}

type ResponsesNativeReasoning struct {
	Effort  provider.EffortGear  `json:"effort,omitzero"`
	Summary provider.SummaryGear `json:"summary,omitzero"`
}

type SnapReasoning ResponsesNativeReasoning

func (item *ResponsesNativeReasoning) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if kind := dec.PeekKind(); kind != '{' {
		return fmt.Errorf("reasoning config must be an object, got %v", kind)
	}

	if err := json.UnmarshalDecode(dec,
		(*SnapReasoning)(item),
		provider.GearUnmarshalOptions(provider.Gemini)); err != nil {

		return fmt.Errorf("reasoning Config to Gemini error: %w", err)
	}

	return nil

}

type GeminiResponse struct {
	SystemInstruction string  `json:"system_instruction"`
	InteractionID     *string `json:"previous_interaction_id,omitzero"`
	Store             bool    `json:"store"`
	Stream            bool    `json:"stream"`
	Model             string  `json:"model"`

	Tools []ToolToGemini      `json:"tools"`
	Input []InputItemToGemini `json:"input"`

	Reasoning *ResponsesNativeReasoning `json:"reasoning,omitzero"`

	GenerationConfig GenerationConfigs `json:"generation_config"`
}

type SnapGeminiResponse GeminiResponse

func (g *GeminiResponse) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec, (*SnapGeminiResponse)(g)); err != nil {
		return fmt.Errorf("responses to Gemini error: %w", err)
	}

	if g.Reasoning == nil {
		return nil
	}

	g.GenerationConfig.ThinkingLevel = string(g.Reasoning.Effort)
	g.GenerationConfig.ThinkingSummaries = string(g.Reasoning.Summary)

	g.Reasoning = nil
	return nil
}

func (t *ToolToGemini) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if err := json.UnmarshalDecode(dec,
		(*map[string]jsontext.Value)(t)); err != nil {
		return err
	}

	delete(*t, "strict")

	return nil
}

func NewGeminiResponse() GeminiResponse {
	return GeminiResponse{
		SystemInstruction: schemas.SystemPrompt,
		Store:             true,
		GenerationConfig: GenerationConfigs{
			ToolChoice: "auto",
		},
	}
}

func (g *GeminiResponse) ResolveFunctionNames() {
	// ResolveFunctionNames 负责 Gemini 历史上下文中的工具名称关联与协议字段清洗。
	//
	// 此处不执行严格的工具调用配对或出栈校验，仅通过 call_id 建立关联，
	// 尽可能补全 function_result.name，并清除 function_call 中用于关联的临时 CallID。
	// 对于无法建立关联的历史 Item，不在此阶段进行强制阻断。
	//
	// 本方法仅负责历史上下文的协议输出保证，不参与混合工具调用的状态恢复。
	// Local + Remote 混合调用的合并与续接依赖 Gateway 保存的 ToolCache，
	// 不依赖此处的 Name、CallID 等临时关联锚点。
	//
	// 两者职责独立，避免历史上下文清洗影响工具调用的实际业务调度。
	callMapping := make(map[string]*string)
	resultIndexes := make([]int, 0)

	for idx, item := range g.Input {
		switch item.Type {
		case "function_call":
			g.Input[idx].CallID = nil

			if item.CallID == nil {
				continue
			}

			if item.Name == nil || *item.Name == "" {
				continue
			}

			callMapping[*item.CallID] = item.Name

		case "function_result":
			if item.CallID == nil {
				continue
			}

			resultIndexes = append(resultIndexes, idx)
		}
	}

	for _, index := range resultIndexes {
		if g.Input[index].CallID == nil {
			continue
		}

		name, ok := callMapping[*g.Input[index].CallID]
		if !ok {
			continue
		}

		g.Input[index].Name = name
	}
}
