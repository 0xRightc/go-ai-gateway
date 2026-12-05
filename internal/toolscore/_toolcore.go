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
	localFunc     map[provider.Name][]map[string]jsontext.Value
	funcMapping   map[string]LocalTool
	localFuncList map[provider.Name][]string
	DB            *database.DBStore
	Loc           *time.Location
	client        *apiclient.APIClient

	searchConfig   configstore.WebSearchConfig
	providerConfig map[provider.Name]configstore.ProviderConfig

	mcpFunc []map[string]jsontext.Value
}

func NewToolsCore(
	db *database.DBStore,
	globalConfig configstore.GlobalConfig,
	client *apiclient.APIClient,
) (*ToolsCore, error) {

	t := &ToolsCore{
		funcMapping:   make(map[string]LocalTool),
		localFunc:     make(map[provider.Name][]map[string]jsontext.Value),
		localFuncList: make(map[provider.Name][]string),
		mcpFunc:       make([]map[string]jsontext.Value, 0),
		DB:            db,
		client:        client,

		searchConfig:   globalConfig.WebSearch,
		providerConfig: globalConfig.ProviderMap,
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

func (t *ToolsCore) GetLocalTool(name provider.Name) ([]map[string]jsontext.Value, error) {
	var tools []map[string]jsontext.Value
	var nativeTools []map[string]jsontext.Value

	switch name {
	case provider.Claude:
		tools = t.localFunc[provider.Claude]
		//nativeTools = append(nativeTools, map[string]jsontext.Value{
		//	"type": jsontext.Value(`"web_search_20260318"`),
		//	"name": jsontext.Value(`"web_search"`),
		//})

	case provider.Openai:
		tools = t.localFunc[provider.Openai]
		nativeTools = append(nativeTools, map[string]jsontext.Value{
			"type": jsontext.Value(`"web_search"`),
		})

	case provider.Gemini:
		tools = t.localFunc[provider.Gemini]
		nativeTools = append(nativeTools, map[string]jsontext.Value{
			"type":         jsontext.Value(`"google_search"`),
			"search_types": jsontext.Value(`["web_search"]`),
		})

	default:
		tools = t.localFunc[provider.Openai]
	}

	if tools == nil {
		return nil, fmt.Errorf("tools not found for %s", name)
	}

	config, ok := t.providerConfig[name]
	if !ok {
		return nil, fmt.Errorf("%s not found for %s", name, name)
	}

	tools = slices.Clone(tools)
	if config.EnableNativeWebSearch {
		tools = append(tools, nativeTools...)
	}

	return tools, nil
}

func (t *ToolsCore) GetLocalToolList(name provider.Name) ([]string, error) {
	tools, ok := t.localFuncList[name]
	if !ok {
		return nil, fmt.Errorf("tools not found for %s", name)
	}

	return tools, nil
}

func (t *ToolsCore) builderMcpTools(schema map[string]jsontext.Value) {
	newSchema := maps.Clone(schema)
	inputSchema := newSchema["parameters"]

	newSchema["inputSchema"] = inputSchema
	delete(newSchema, "parameters")
	delete(newSchema, "strict")
	delete(newSchema, "type")

	t.mcpFunc = append(t.mcpFunc, newSchema)

}

func (t *ToolsCore) GetMcpTools() []map[string]jsontext.Value {
	return slices.Clone(t.mcpFunc)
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

		if _, exists := t.funcMapping[name]; exists {
			return fmt.Errorf("LocalTool 重复注册: %s", name)
		}

		t.funcMapping[name] = tool

		t.localFunc[provider.Openai] = append(
			t.localFunc[provider.Openai],
			schema,
		)
		t.localFuncList[provider.Openai] = append(t.localFuncList[provider.Openai], name)

		geminiSchema := maps.Clone(schema)
		delete(geminiSchema, "strict")

		t.localFunc[provider.Gemini] = append(
			t.localFunc[provider.Gemini],
			geminiSchema,
		)
		t.localFuncList[provider.Gemini] = append(t.localFuncList[provider.Gemini], name)

		claudeSchema := maps.Clone(schema)
		parameters := claudeSchema["parameters"]
		claudeSchema["input_schema"] = parameters
		delete(claudeSchema, "parameters")
		delete(claudeSchema, "type")

		t.localFunc[provider.Claude] = append(t.localFunc[provider.Claude], claudeSchema)
		t.localFuncList[provider.Claude] = append(t.localFuncList[provider.Claude], name)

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
		toolDef, ok := t.funcMapping[tool.Name]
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
