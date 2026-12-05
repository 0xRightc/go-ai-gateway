package toolscore

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/apiclient"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/database"
	"go-ai-gateway/internal/frontend"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/services/toolcalls"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"time"
)

type ToolDeps struct {
	DB           *database.DBStore
	Context      context.Context
	Headers      frontend.HeadersMeta
	Loc          *time.Location
	searchConfig configstore.WebSearchConfig
	client       *apiclient.APIClient
}

type ToolsCore struct {
	toolSchemas  []map[string]jsontext.Value
	toolRegistry map[string]LocalTool

	mcpToolSchemas []map[string]jsontext.Value

	DB     *database.DBStore
	Loc    *time.Location
	client *apiclient.APIClient

	providerConfig map[provider.Name]configstore.ProviderConfig
	searchConfig   configstore.WebSearchConfig
}

func NewToolsCore(
	db *database.DBStore,
	globalConfig configstore.GlobalConfig,
	client *apiclient.APIClient,
) (*ToolsCore, error) {

	t := &ToolsCore{
		toolRegistry:   make(map[string]LocalTool),
		mcpToolSchemas: make([]map[string]jsontext.Value, 0),
		DB:             db,
		client:         client,

		providerConfig: globalConfig.ProviderMap,
		searchConfig:   globalConfig.WebSearch,
	}

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	t.Loc = loc

	if err := t.registerLocalFunc(); err != nil {
		return nil, err
	}

	return t, nil
}

var ProviderNativeTools = map[provider.Name][]map[string]jsontext.Value{
	provider.Openai: {
		{"type": jsontext.Value(`"web_search"`)},
	},
	provider.Gemini: {
		{"type": jsontext.Value(`"google_search"`), "search_types": jsontext.Value(`["web_search"]`)},
	},
	provider.Claude: {
		{"type": jsontext.Value(`"web_search_20260318"`), "name": jsontext.Value(`"web_search"`)},
	},
}

func (t *ToolsCore) GetNativeTools(name provider.Name) []map[string]jsontext.Value {
	var nativeTools []map[string]jsontext.Value

	natives := ProviderNativeTools[name]
	for _, native := range natives {
		nativeTools = append(nativeTools, maps.Clone(native))
	}

	return nativeTools
}

func (t *ToolsCore) GetLocalTool(name provider.Name) []map[string]jsontext.Value {
	if name != provider.Openai && name != provider.Gemini {
		slog.Error("Internal task orchestration only supports OpenAI and Gemini", "name", name)
		return nil
	}

	var toolSchemas []map[string]jsontext.Value

	if t.providerConfig[name].EnableInternalTools {
		for _, schema := range t.toolSchemas {
			toolSchemas = append(toolSchemas, maps.Clone(schema))
		}
	}

	return toolSchemas
}

func (t *ToolsCore) GetLocalToolList(name provider.Name) []string {
	if !t.providerConfig[name].EnableInternalTools {
		return nil
	}

	return slices.Collect(maps.Keys(t.toolRegistry))
}

func (t *ToolsCore) builderMcpTools(schema map[string]jsontext.Value) {
	newSchema := maps.Clone(schema)
	inputSchema := newSchema["parameters"]

	newSchema["inputSchema"] = inputSchema
	delete(newSchema, "parameters")
	delete(newSchema, "strict")
	delete(newSchema, "type")

	t.mcpToolSchemas = append(t.mcpToolSchemas, newSchema)

}

func (t *ToolsCore) GetMcpTools() []map[string]jsontext.Value {
	return slices.Clone(t.mcpToolSchemas)
}

func (t *ToolsCore) registerLocalFunc() error {
	// OpenAi 注册工具,将提供给通用协议的其他Provider
	rawTool := []LocalTool{
		UsageTool{},
		GetTime{},
	}
	if t.searchConfig.Name != "" {
		rawTool = append(rawTool, WebSearch{})
	}

	for _, tool := range rawTool {
		schema, err := tool.MetaData()
		if err != nil {
			return err
		}

		name := tool.ToolName()

		if _, exists := t.toolRegistry[name]; exists {
			return fmt.Errorf("LocalTool 重复注册: %s", name)
		}

		t.toolRegistry[name] = tool
		t.toolSchemas = append(t.toolSchemas, schema)

		t.builderMcpTools(schema)
	}

	return nil
}

func buildErrorText(toolName string, errCode int, rootCase string) jsontext.Value {
	var errText string

	switch errCode {
	case 0:
		errText = fmt.Sprintf(
			` <tool_error_notice>
        [Error Type] Tool Not Found
        [Tool Name] %s

        [Details]
        The requested tool is not registered in the local tool registry and could not be executed.

        [Guidance]
        - Do not repeat the same tool call with the same unavailable name.
        - If an equivalent tool is available, use its registered name and expected arguments.
        - Otherwise, continue without this tool and inform the user if the missing capability prevents completing the request.
        - Do not claim that the tool was executed successfully.
        </tool_error_notice>`, toolName)
	case 1:
		errText = fmt.Sprintf(
			`                <tool_error_notice>
        [Error Type] Internal Tool Execution Error
        [Tool Name] %s

        [Details]
        The tool was found, but its execution failed due to an internal error.
        Reported cause: %s

        [Guidance]
        - This failure occurred during local tool execution. It does not necessarily indicate an invalid tool name or incorrect arguments.
        - Do not assume the requested operation completed successfully.
        - Avoid immediately repeating the same call without evidence that retrying would help.
        - Continue with other independent operations when safe and appropriate.
        - If this failure prevents completing the user's request, explain the limitation clearly without inventing results.
        </tool_error_notice>`, toolName, cmp.Or(rootCase, "unknown"))

	default:
		errText = fmt.Sprintf(
			"Unknown local tool error (code: %d, tool: %s)",
			errCode,
			toolName,
		)

	}

	errValue, _ := json.Marshal(
		struct {
			Error    bool   `json:"error"`
			ToolName string `json:"tool_name"`
			Text     string `json:"text"`
		}{
			Error:    true,
			ToolName: toolName,
			Text:     errText,
		},
	)

	return errValue
}

func (t *ToolsCore) ExecuteFunc(
	state *toolcalls.ToolCallState,
	ctx context.Context,
	webuiHeader frontend.HeadersMeta) {

	deps := &ToolDeps{
		DB:           t.DB,
		Context:      ctx,
		Headers:      webuiHeader,
		Loc:          t.Loc,
		searchConfig: t.searchConfig,
		client:       t.client,
	}

	for i, tool := range state.Local {
		toolDef, ok := t.toolRegistry[tool.Name]
		if !ok {
			slog.Error(
				"非法 Local Tool",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorText(tool.Name, 0, "")
			continue
		}

		toolValue := reflect.New(reflect.TypeOf(toolDef)).Interface()

		if err := json.Unmarshal(tool.ArgsJSON, toolValue); err != nil {
			slog.Error(
				"Local Tool 参数反序列化失败",
				"tool", tool.Name,
				"call_id", tool.CallID,
				"err", err,
				"args", string(tool.ArgsJSON),
			)
			state.Local[i].ResultJSON = buildErrorText(tool.Name, 1, err.Error())
			continue
		}

		toolSchema, ok := toolValue.(LocalTool)
		if !ok {
			slog.Error(
				"非法 Local Tool 反射类型",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorText(tool.Name, 1, "Internal tool error: tool interface mismatch")
			continue
		}

		result, err := toolSchema.Execute(deps)
		if err != nil {
			slog.Error(
				"Local Tool 执行失败",
				"tool", tool.Name,
				"call_id", tool.CallID,
				"err", err,
				"args", string(tool.ArgsJSON),
			)
			state.Local[i].ResultJSON = buildErrorText(tool.Name, 1, err.Error())
			continue
		}

		state.Local[i].ResultJSON = result

	}
}
