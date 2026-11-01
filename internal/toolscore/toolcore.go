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
			provider.Claude: {},
		},
	}

	if err := t.registerLocalFunc(); err != nil {
		return nil, err
	}

	return t, nil
}

func (t *ToolsCore) registerLocalFunc() error {
	rawTool := []LocalTool{
		UsageTool{},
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

		for providerName := range t.localFunc {
			cloneSchema := maps.Clone(schema)
			switch providerName {
			case provider.Gemini:
				delete(cloneSchema, "strict")

			case provider.Claude:
				delete(cloneSchema, "strict")
				delete(cloneSchema, "type")

				cloneSchema["input_schema"] = cloneSchema["parameters"]
				delete(cloneSchema, "parameters")

			}

			t.localFunc[providerName] = append(t.localFunc[providerName], cloneSchema)
		}
	}

	return nil
}
