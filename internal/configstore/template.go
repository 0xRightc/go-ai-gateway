package configstore

import "go-ai-gateway/internal/provider"

const openWebUIRemoteFuncTemplate = `
# ============================================================
# OpenWebUI Remote Tools 白名单
# ============================================================
#
# 说明：
#   这里配置的是允许 OpenWebUI 穿透 Gateway 暴露给 Provider 的工具。
#
#   OpenWebUI 会在每次请求的 tools[] 中动态携带当前可用工具。
#   Gateway 不维护这些工具的 JSON Schema，也不负责执行这些工具。
#
#   Gateway 只根据本白名单进行过滤：
#
#       OpenWebUI tools[]
#               ↓
#       openwebui_tools.allow
#               ↓
#       保留白名单内工具
#               ↓
#       与 Gateway 本地工具合并
#               ↓
#       Provider Adapter
#
#   白名单之外的 OpenWebUI Tool 一律丢弃。
#
# ============================================================
`

const filterModelsTemplate = `
    # ============================================================
    # Provider 模型过滤规则
    # ============================================================
    #
    # YAML Schema:
    #
    #   provider_name:
    #     - "regex_rule"
    #     - "regex_rule"
    #
    # 每个 Provider 对应一个正则表达式列表 list[str]。
    #
    # 规则：
    #   - 普通正则：匹配符合条件的模型
    #   - 以 ! 开头：排除符合该正则的模型
    #
    # Example:
    #
    # openai:
    #   - "^gpt-(5\\.6|6)"
    #   - "!-\\d{8}$"
    #
    # gemini:
    #   - "^gemini-3\\.[0-9]-(pro|pro-preview)$"
    #
    # ============================================================
`
const providerERRTemplate = `
    # ============================================================
    # Provider 可重试错误码配置
    # ============================================================
    #
    # YAML Schema:
    #
    #   <provider_name>:
    #     - <error_code>
    #     - <error_code>
    #
    # 每个 Provider 对应一个错误码列表 list[str]。
    # 当上游 Provider 返回配置中的错误码时，
    # Gateway 将按照对应的重试 / 降速策略进行处理。
    #
    # 注意：
    #   - Provider 名称必须与 Gateway 中定义的 Provider 保持一致。
    #   - error_code 必须使用 Provider 实际返回的错误 code。
    #
    # Example:
    #
    # gemini:
    #   - rate_limit_exceeded
    #   - too_many_requests
    #   - api_error
    #   - service_unavailable
    #
    # openai:
    #   - slow_down
    #   - server_is_overloaded
    #
    # ============================================================
`

var templates = map[string]string{
	"remote_tool.yaml":       openWebUIRemoteFuncTemplate,
	"filter_models.yaml":     filterModelsTemplate,
	"provider_err_code.yaml": providerERRTemplate,
}

var DefaultProviderErrors = map[provider.Name][]string{
	provider.Gemini: {
		"rate_limit_exceeded",
		"too_many_requests",
		"api_error",
		"service_unavailable",
	},
	provider.Openai: {
		"slow_down",
		"server_is_overloaded",
	},
	provider.Claude: {
		"conflict_error",
		"api_error",
		"timeout_error",
		"overloaded_error",
	},
}
