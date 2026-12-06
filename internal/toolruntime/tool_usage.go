package toolruntime

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"go-ai-gateway/internal/toolruntime/schemagen"
	"reflect"
	"time"
)

type LocalTool interface {
	/*
		Execute 返回工具执行结果的原始 JSON Value。
		JSON 类型不限于 Object，也可以是 Array、String、
		Number、Boolean 或 Null。

		工具执行层不负责协议包装或二次 JSON 序列化。
		调用方根据目标协议决定如何使用该结果。
	*/
	MetaData() (map[string]jsontext.Value, error)
	ToolName() string
	Execute(deps *ToolDeps) (jsontext.Value, error)
}

func toJSONValue(data any) (jsontext.Value, error) {
	return json.Marshal(data)
}

type UsageTool struct {
	StartTime string `json:"start_time" desc:"查询token消耗的起始时间，请结合问题进行分析，格式严格限制于：RFC3339" required:"true"`
	EndTime   string `json:"end_time" desc:"查询token消耗的结束时间，请结合问题进行分析，格式严格限制于：RFC3339" required:"true"`
}

func (u UsageTool) MetaData() (map[string]jsontext.Value, error) {
	name, err := toJSONValue(u.ToolName())
	if err != nil {
		return nil, err
	}

	schema, err := schemagen.SchemaHandler(reflect.TypeOf(u))
	if err != nil {
		return nil, err
	}

	schemaJSON, err := toJSONValue(schema)
	if err != nil {
		return nil, err
	}

	toolSchema := map[string]jsontext.Value{
		"type":        jsontext.Value(`"function"`),
		"name":        name,
		"description": jsontext.Value(`"用于查询数据库中存储的tokens消耗记录，如有需求可以调用"`),
		"parameters":  schemaJSON,
		"strict":      jsontext.Value(`true`),
	}

	return toolSchema, nil

}

func (u UsageTool) Execute(deps *ToolDeps) (jsontext.Value, error) {
	if u.EndTime == "" || u.StartTime == "" {
		return nil, errors.New("GetUsage incomplete parameters")
	}

	startTime, err := time.Parse(time.RFC3339, u.StartTime)
	if err != nil {
		return nil, err
	}
	endTime, err := time.Parse(time.RFC3339, u.EndTime)
	if err != nil {
		return nil, err
	}
	if startTime.After(endTime) {
		return nil, errors.New("start_time must not be later than end_time")
	}

	startStamp := startTime.Unix()
	endStamp := endTime.Unix()

	result, err := deps.DB.GetUsageConsume(deps.Headers.UserID, startStamp, endStamp, deps.Context)
	if err != nil {
		return nil, err
	}

	if len(result) == 0 {
		return json.Marshal("指定时间范围内没有 Token 使用记录")
	}

	resultJson, err := json.Marshal(result)
	return resultJson, err
}

func (u UsageTool) ToolName() string {
	return "GetUsage"
}

func init() {
	registerTool(UsageTool{})
}
