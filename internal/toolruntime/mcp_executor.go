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
		ExecuteTool 是独立于协议的单次工具执行单元。

		负责工具查找、实例化、参数反序列化、
		请求级依赖注入及工具业务执行。

		工具执行结果为原始 JSON Value，不限定具体 JSON 类型，
		不进行字符串化或二次 JSON 序列化。

		本方法不负责工具调用编排、协议响应包装及结果聚合。
		调用方应根据目标协议处理执行结果与错误。

	    字符串化及协议相关的结果包装由调用方负责。
	    正确：{"key":"value"}
		错误："{\"key\":\"value\"}"

        无论工具执行成功或失败，均返回可供 Model 消费的 JSON Value。
        执行失败时，JSON Value 为结构化错误描述，同时返回非 nil error。
        调用方不得仅因 error 非 nil 而丢弃 JSON Value。
        error 用于调用方判断执行状态、记录日志及处理协议相关行为。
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
