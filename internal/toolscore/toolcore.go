package toolscore

import (
	"fmt"
	"go-ai-gateway/internal/provider"
	"maps"
)

type ToolsCore struct {
	localFunc   map[provider.Name][]map[string]any
	funcMapping map[string]LocalTool
}

func NewToolsCore() (*ToolsCore, error) {
	t := &ToolsCore{
		funcMapping: make(map[string]LocalTool),
		localFunc: map[provider.Name][]map[string]any{
			provider.Openai: {},
			provider.Gemini: {},
		},
	}

	if err := t.registerLocalFunc(); err != nil {
		return nil, err
	}

	return t, nil
}

func (t *ToolsCore) GetLocalTool(name provider.Name) ([]map[string]any, error) {
	var tools []map[string]any

	switch name {
	case provider.Claude:
		return nil, fmt.Errorf("not support Claude, 网关发生业务穿透事件")
	case provider.Openai:
		tools = t.localFunc[provider.Openai]
	case provider.Gemini:
		tools = t.localFunc[provider.Gemini]

	default:
		tools = t.localFunc[provider.Openai]
	}

	if tools == nil {
		return nil, fmt.Errorf("tools not found for %s", name)
	}

	return tools, nil
}

func (t *ToolsCore) registerLocalFunc() error {
	// Claude Messages API 的工具调用与 Thinking 状态续接存在额外约束，
	// 当前 Local Tool 实现暂不适配 Claude，仅向 OpenAI 和 Gemini 注册。
	// OpenAi 注册工具,将提供给通用协议的其他Provider
	rawTool := []LocalTool{
		UsageTool{},
		GetTime{},
	}

	for _, tool := range rawTool {
		schema, err := tool.MetaData()
		if err != nil {
			return err
		}

		name := tool.ToolName()

		if _, exists := t.funcMapping[name]; exists {
			return fmt.Errorf("LocalTool 重复注册: %s", name)
		}

		t.funcMapping[name] = tool

		t.localFunc[provider.Openai] = append(
			t.localFunc[provider.Openai],
			schema,
		)

		geminiSchema := maps.Clone(schema)
		delete(geminiSchema, "strict")

		t.localFunc[provider.Gemini] = append(
			t.localFunc[provider.Gemini],
			geminiSchema,
		)
	}

	return nil
}
