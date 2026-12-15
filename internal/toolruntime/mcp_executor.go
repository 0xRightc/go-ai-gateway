package toolruntime

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"go-ai-gateway/internal/frontend"
	"log/slog"
	"reflect"
)

/*
ExecuteTool is a protocol-agnostic single-tool execution unit.

It handles tool lookup, instantiation, argument unmarshaling,
request-scoped dependency injection, and tool execution.

The returned result is a raw JSON value (any valid JSON type)
without stringification or double JSON serialization.

This method does not handle tool orchestration, protocol response
wrapping, or result aggregation. Callers are responsible for
stringification and protocol-specific wrapping:
  Correct:   {"key":"value"}
  Incorrect: "{\"key\":\"value\"}"

Whether execution succeeds or fails, a model-consumable JSON value is
returned. On failure, the JSON value contains a structured error
payload alongside a non-nil error. Callers must not discard the JSON
value solely because err != nil; the error is used for status checks,
logging, and protocol-level handling.
*/

func (t *ToolsCore) ExecuteTool(
	name string,
	arguments jsontext.Value,
	ctx context.Context,
	headers frontend.HeadersMeta,
) (jsontext.Value, error) {
	toolDef, ok := t.toolRegistry[name]
	if !ok {
		return buildErrorDesc(name, NotFound), fmt.Errorf("tool %s not found", name)
	}

	toolValue := reflect.New(reflect.TypeOf(toolDef)).Interface()

	if err := json.Unmarshal(arguments, toolValue); err != nil {
		return buildErrorDesc(name, InvalidArgs, err.Error()), err
	}

	deps := t.buildNewDeps(ctx, headers)

	instance, ok := toolValue.(LocalTool)
	if !ok {
		slog.Error("Reflection instance type error", "toolName", name)
		return buildErrorDesc(name, ExecutionFailed, "Internal tool error: tool interface mismatch"),
			fmt.Errorf("internal tool error: tool interface mismatch")
	}

	result, err := instance.Execute(&deps)
	if err != nil {
		return buildErrorDesc(name, ExecutionFailed, err.Error()), err
	}

	return result, nil
}
