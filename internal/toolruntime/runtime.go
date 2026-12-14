package toolruntime

import (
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
	"go-ai-gateway/internal/toolruntime/nativetools"
	"iter"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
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
	baseDeps       ToolDeps

	providerConfig map[provider.Name]configstore.ProviderConfig
	searchConfig   configstore.WebSearchConfig

	providerNativeTools map[provider.Name][]map[string]jsontext.Value
}

func (t *ToolsCore) buildInitDeps(db *database.DBStore, client *apiclient.APIClient) (ToolDeps, error) {
	deps := ToolDeps{
		DB:           db,
		searchConfig: t.searchConfig,
		client:       client,
	}

	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return deps, fmt.Errorf("load time location failed %v", err)
	}
	deps.Loc = loc

	return deps, nil
}

func (t *ToolsCore) buildNewDeps(
	ctx context.Context,
	webuiHeader frontend.HeadersMeta) ToolDeps {
	baseDeps := t.baseDeps

	baseDeps.Context = ctx
	baseDeps.Headers = webuiHeader

	return baseDeps
}

func NewToolsCore(
	db *database.DBStore,
	globalConfig configstore.GlobalConfig,
	client *apiclient.APIClient,
) (*ToolsCore, error) {

	t := &ToolsCore{
		toolRegistry:        make(map[string]LocalTool),
		mcpToolSchemas:      make([]map[string]jsontext.Value, 0),
		providerNativeTools: make(map[provider.Name][]map[string]jsontext.Value),

		providerConfig: globalConfig.ProviderMap,
		searchConfig:   globalConfig.WebSearch,
	}

	if err := t.buildNativeTool(); err != nil {
		return nil, err
	}

	deps, err := t.buildInitDeps(db, client)
	if err != nil {
		return nil, err
	}
	t.baseDeps = deps

	if err := t.registerLocalFunc(getToolPrototypes()); err != nil {
		return nil, err
	}

	return t, nil
}

func (t *ToolsCore) buildNativeTool() error {
	// Claude 原生 Server Tools 不开放。
	// 当前 Gateway 以 OpenAI Responses 为统一协议，不维护 Claude 原生
	// Content Blocks 的完整历史状态。
	//
	// Claude Server Tools 可能包含目标协议无法承载的原生执行状态。
	// Web Search 抓包实测表明，丢弃或修改相关工具结果可能导致历史
	// 回答语义异常，甚至触发 Thinking Block 一致性校验错误。
	//
	// 在当前架构约束下，不保证 Claude 原生 Server Tools 的无损往返，
	// 因此不予注册。普通 Function Tools 不受此限制。
	var embedTools map[provider.Name][]map[string]jsontext.Value
	if err := json.Unmarshal(nativetools.NativeEmbedTools, &embedTools); err != nil {
		return fmt.Errorf("native tool unmarshal failed %w", err)
	}

	for pName, cfg := range t.providerConfig {
		if len(cfg.NativeToolList) == 0 {
			continue
		}

		nativeTools := embedTools[pName]
		if len(nativeTools) == 0 {
			continue
		}

		var parseErr error

		enabled := slices.DeleteFunc(nativeTools, func(item map[string]jsontext.Value) bool {
			itemType, err := jsontext.AppendUnquote(nil, item["type"])
			if err != nil {
				slog.Error("failed to parse native tool type", "type", itemType, "err", err)
				parseErr = fmt.Errorf("failed to parse native tool type: %w", err)
				return true
			}
			return !slices.ContainsFunc(cfg.NativeToolList, func(toolName string) bool {
				toolName = strings.TrimSpace(strings.ToLower(toolName))
				return toolName == string(itemType)
			})
		})

		if parseErr != nil {
			return fmt.Errorf("parse native tool type failed: %w", parseErr)
		}

		t.providerNativeTools[pName] = enabled
	}

	return nil

}

func (t *ToolsCore) GetNativeTools(name provider.Name) []map[string]jsontext.Value {
	var nativeTools []map[string]jsontext.Value

	natives := t.providerNativeTools[name]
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

func (t *ToolsCore) registerLocalFunc(Prototypes iter.Seq[LocalTool]) error {
	for tool := range Prototypes {
		if tool.ToolName() == "WebSearch" && t.searchConfig.Name == "" {
			continue
		}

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

func (t *ToolsCore) ExecuteFunc(
	state *toolcalls.ToolCallState,
	ctx context.Context,
	webuiHeader frontend.HeadersMeta) {
	/*
			ExecuteFunc 用于旧版内部工具编排链路，负责批量执行
			ToolCallState 中收集的本地工具，并回填执行结果。

			ResultJSON 保存原始 JSON Value，不限定具体 JSON 类型。
			执行失败时，将错误信息构建为 JSON Object 后同样写入 ResultJSON。

			本方法不负责 Provider 协议层的工具结果包装，
			也不对执行结果进行二次 JSON 序列化。

			正确：{"key":"value"}
			错误："{\"key\":\"value\"}"
		    字符串化及协议相关的结果包装由调用方负责。
	*/

	deps := t.buildNewDeps(ctx, webuiHeader)

	for i, tool := range state.Local {
		toolDef, ok := t.toolRegistry[tool.Name]
		if !ok {
			slog.Error(
				"非法 Local Tool",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, NotFound)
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
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, InvalidArgs, err.Error())
			continue
		}

		toolSchema, ok := toolValue.(LocalTool)
		if !ok {
			slog.Error(
				"非法 Local Tool 反射类型",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, ExecutionFailed, "Internal tool error: tool interface mismatch")
			continue
		}

		result, err := toolSchema.Execute(&deps)
		if err != nil {
			slog.Error(
				"Local Tool 执行失败",
				"tool", tool.Name,
				"call_id", tool.CallID,
				"err", err,
				"args", string(tool.ArgsJSON),
			)
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, ExecutionFailed, err.Error())
			continue
		}

		state.Local[i].ResultJSON = result

	}
}
