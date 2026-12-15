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
	// Claude native server tools are intentionally disabled.
	// The gateway uses OpenAI Responses as its unified protocol and does not maintain
	// full native Claude content block history.
	//
	// Claude server tools may carry native execution state that cannot be represented
	// in the target protocol. Packet captures of web search showed that dropping or
	// altering those tool results can corrupt historical semantics or trigger
	// thinking-block consistency validation errors.
	//
	// Under the current architecture, lossless round-tripping for Claude native
	// server tools is not guaranteed, so they are not registered. Standard function
	// tools are unaffected.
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
			return fmt.Errorf("duplicate LocalTool registration: %s", name)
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
		ExecuteFunc serves the legacy internal tool orchestration path, executing
		local tools collected in ToolCallState in batch and writing back results.

		ResultJSON stores a raw JSON value (any valid JSON type). On failure,
		a structured error JSON object is written to ResultJSON.

		This method does not wrap results for provider protocols or double-serialize JSON:
		  Correct:   {"key":"value"}
		  Incorrect: "{\"key\":\"value\"}"
		Callers are responsible for stringification and protocol-specific wrapping.
	*/

	deps := t.buildNewDeps(ctx, webuiHeader)

	for i, tool := range state.Local {
		toolDef, ok := t.toolRegistry[tool.Name]
		if !ok {
			slog.Error(
				"invalid local tool",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, NotFound)
			continue
		}

		toolValue := reflect.New(reflect.TypeOf(toolDef)).Interface()

		if err := json.Unmarshal(tool.ArgsJSON, toolValue); err != nil {
			slog.Error(
				"failed to unmarshal local tool arguments",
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
				"invalid local tool reflection type",
				"tool", tool.Name,
			)
			state.Local[i].ResultJSON = buildErrorDesc(tool.Name, ExecutionFailed, "Internal tool error: tool interface mismatch")
			continue
		}

		result, err := toolSchema.Execute(&deps)
		if err != nil {
			slog.Error(
				"local tool execution failed",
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
