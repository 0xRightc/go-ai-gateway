package toolruntime

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"go-ai-gateway/internal/schemas"
	"go-ai-gateway/internal/toolruntime/schemagen"
	"net/http"
	"reflect"
)

type WebSearch struct {
	SearchQueries []string `json:"search_queries" desc:"根据检索目标构造简洁、明确且相互补充的英文关键词查询语句，每条查询建议包含3至6个单词，至少提供1条，推荐提供2至3条，以覆盖不同检索方向，避免重复或仅对同一查询进行措辞变换" nullable:"false"`
	Objective     string   `json:"objective" desc:"使用英文自然语言描述完整的检索目标，明确需要获取的信息、相关背景、关键限定条件及来源或时效要求，确保检索目标具有独立且完整的语义，使搜索服务无需依赖当前对话上下文即可理解检索意图" nullable:"false"`
	AfterDate     string   `json:"after_date" desc:"限制搜索结果的内容发布时间，仅检索指定日期当天及之后发布的内容，使用 YYYY-MM-DD 格式。对于近期新闻、市场动态、政策变化、软件版本等具有明确时效性要求的查询，应根据当前日期及用户需求合理设置；无需限制发布时间时传入 null" nullable:"true"`
	Mode          string   `json:"mode" desc:"检索模式，可选 fast 或 advanced。fast 侧重低延迟检索，兼顾检索速度与结果质量；advanced 侧重更深入的多跳检索、复杂信息关联及相关证据提取，具有更高的检索延迟" enum:"fast,advanced" nullable:"false"`
}

func (w WebSearch) MetaData() (map[string]jsontext.Value, error) {
	schema, err := schemagen.SchemaHandler(reflect.TypeOf(w))
	if err != nil {
		return nil, err
	}

	schemaJSON, err := toJSONValue(schema)
	if err != nil {
		return nil, err
	}

	name, err := toJSONValue(w.ToolName())
	if err != nil {
		return nil, err
	}

	return map[string]jsontext.Value{
		"type":        jsontext.Value(`"function"`),
		"name":        name,
		"description": jsontext.Value(`"根据用户需求及当前任务进行互联网信息检索。若当前模型已提供可用的原生联网搜索工具，应优先使用原生搜索能力；当原生搜索不可用或无法满足当前检索需求时，可调用本工具作为补充。"`),
		"parameters":  schemaJSON,
		"strict":      jsontext.Value(`true`),
	}, nil
}

func (w WebSearch) ToolName() string {
	return "WebSearch"
}

func (w WebSearch) buildSearchConfig(config configstore.WebSearchConfig) (schemas.Request, error) {
	schema := ParallelConfig{
		SearchQueries: w.SearchQueries,
		Objective:     w.Objective,
		MaxCharsTotal: config.MaxCharsTotal,
		Mode:          new(w.Mode),
		AdvancedSettings: AdvancedConfig{
			MaxResults: config.MaxResults,
		},
	}

	if config.MaxResults != nil {
		schema.AdvancedSettings.MaxResults = config.MaxResults
	}

	if w.AfterDate != "" {
		schema.AdvancedSettings.SourcePolicy.AfterDate = &w.AfterDate
	}

	dataBytes, err := json.Marshal(schema)
	if err != nil {
		return schemas.Request{}, err
	}

	return schemas.Request{
		Method:   http.MethodPost,
		Provider: provider.Parallel,
		Body:     dataBytes,
	}, nil
}

func (w WebSearch) Execute(deps *ToolDeps) (jsontext.Value, error) {
	if w.Objective == "" || len(w.SearchQueries) == 0 {
		return nil, errors.New("both objective and search_queries are required")
	}

	if w.Mode != "fast" && w.Mode != "advanced" {
		return nil, errors.New("mode must be fast or advanced")
	}

	switch deps.searchConfig.Name {
	case provider.Parallel:
		schema, err := w.buildSearchConfig(deps.searchConfig)
		if err != nil {
			return nil, err
		}
		schema.ReqCtx = deps.Context

		resp, err := deps.client.DoRun(schema)
		if err != nil {
			return nil, err
		}
		defer func() {
			_ = resp.Body.Close()
		}()

		var results ParallelResponse
		if err := json.UnmarshalRead(resp.Body, &results); err != nil {
			return nil, err
		}

		if results.Results.Kind() != '[' {
			return nil, errors.New("invalid search response: expected results array")
		}

		return json.Marshal(results)

	default:
		return nil, fmt.Errorf("unsupported search provider: %s", deps.searchConfig.Name)
	}

}

func init() {
	registerTool(WebSearch{})
}
