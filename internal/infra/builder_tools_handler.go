package infra

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/toolruntime"
	"slices"
)

func RemoteFilter[M ~map[string]jsontext.Value, S []M](filter []string, tools S) S {
	return slices.DeleteFunc(tools, func(item M) bool {
		nameValue, ok := item["name"]
		if !ok {
			return true
		}
		var name string
		if err := json.Unmarshal(nameValue, &name); err != nil {
			return true
		}

		return !slices.Contains(filter, name)
	})
}

func formatToolSchemas[T ~map[string]jsontext.Value](name provider.Name, tools []T) ([]T, error) {
	var newTools []T
	repeated := make(map[string]struct{})

	for _, tool := range tools {
		params, ok := tool["parameters"]
		if !ok {
			inputSchema, ok := tool["inputSchema"]
			if !ok {
				return nil, fmt.Errorf(
					"input tools parameters are missing. name：%q", tool["name"])
			}
			params = inputSchema
		}

		if params.Kind() != '{' {
			return nil, fmt.Errorf("invalid parameter passed to input tools")
		}

		toolName, ok := tool["name"]
		if !ok {
			return nil, fmt.Errorf("invalid tool name passed to input tools")
		}

		var decodedName string
		if err := json.Unmarshal(toolName, &decodedName); err != nil || decodedName == "" {
			return nil, fmt.Errorf("invalid tool name passed to input tools")
		}

		if _, ok = repeated[decodedName]; ok {
			return nil, fmt.Errorf("duplicate tool name passed to input tools")
		}

		repeated[decodedName] = struct{}{}

		tool["type"] = jsontext.Value(`"function"`)
		tool["parameters"] = params
		delete(tool, "inputSchema")

		switch name {
		case provider.Openai, provider.Xai, provider.Deepseek:

		case provider.Claude:
			delete(tool, "parameters")
			delete(tool, "type")
			tool["input_schema"] = params

		case provider.Gemini:
			delete(tool, "strict")

		default:
			return nil, fmt.Errorf("unsupported tool schema provider: %q", name)
		}

		newTools = append(newTools, tool)
	}

	return newTools, nil

}
func cleanDenyTool[T ~map[string]jsontext.Value](tools []T, denyList []string) []T {
	return slices.DeleteFunc(tools, func(item T) bool {
		nameValue, ok := item["name"]
		if !ok {
			return true
		}
		var name string
		if err := json.Unmarshal(nameValue, &name); err != nil {
			return true
		}

		return slices.Contains(denyList, name)
	})
}

func BuilderToolsHandler[T ~map[string]jsontext.Value](
	name provider.Name,
	currentTools []T,
	settings *configstore.Settings,
	toolCore *toolruntime.ToolsCore) ([]T, error) {

	denyList := settings.GetDenyTools()
	providerConfig := settings.GlobalConfig.ProviderMap[name]

	currentTools = cleanDenyTool(currentTools, denyList)

	if providerConfig.EnableInternalTools {
		internalTools := toolCore.GetLocalTool(name)
		for _, tool := range internalTools {
			currentTools = append(currentTools, tool)
		}
	}

	newCurrentTools, err := formatToolSchemas(name, currentTools)
	if err != nil {
		return nil, err
	}

	if providerConfig.EnableNativeWebSearch {
		nativeTools := toolCore.GetNativeTools(name)
		for _, tool := range nativeTools {
			newCurrentTools = append(newCurrentTools, tool)
		}
	}

	return newCurrentTools, nil
}
