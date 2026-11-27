package toolscore

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"go-ai-gateway/internal/toolscore/schemagen"
	"reflect"
	"strconv"
	"strings"
	"time"
)

type LocalTool interface {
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

type GetTime struct{}

func (g GetTime) Execute(deps *ToolDeps) (jsontext.Value, error) {
	nowTime := time.Now().In(deps.Loc).Format(time.RFC3339)
	data, err := json.Marshal(nowTime)
	return data, err
}

func (g GetTime) MetaData() (map[string]jsontext.Value, error) {
	schema, err := schemagen.SchemaHandler(reflect.TypeOf(g))
	if err != nil {
		return nil, err
	}

	schemaJSON, err := toJSONValue(schema)
	if err != nil {
		return nil, err
	}

	name, err := toJSONValue(g.ToolName())
	if err != nil {
		return nil, err
	}
	return map[string]jsontext.Value{
		"type":        jsontext.Value(`"function"`),
		"name":        name,
		"description": jsontext.Value(`"查询当前时间,若有需求可以调用"`),
		"parameters":  schemaJSON,
		"strict":      jsontext.Value(`true`),
	}, nil
}

func (g GetTime) ToolName() string {
	return "GetTime"
}

func (u UsageTool) ToolName() string {
	return "GetUsage"
}

func kindToJsonType(kind reflect.Kind) string {
	switch kind {
	case reflect.String:
		return "string"

	case reflect.Bool:
		return "boolean"

	case reflect.Int, reflect.Int8, reflect.Int16,
		reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16,
		reflect.Uint32, reflect.Uint64:

		return "integer"

	case reflect.Float32, reflect.Float64:
		return "number"

	case reflect.Slice:
		return "array"

	case reflect.Map, reflect.Struct:
		return "object"

	default:
		return ""

	}
}

func reflexSchema(toolStruct LocalTool) (map[string]any, error) {
	schemaType := reflect.TypeOf(toolStruct)

	if schemaType == nil {
		return nil, fmt.Errorf("localTool 类型为 nil")
	}

	if schemaType.Kind() != reflect.Struct {
		return nil, fmt.Errorf(
			"reflexSchema 仅接收 struct，实际类型: %s",
			schemaType,
		)
	}

	properties := make(map[string]any)
	required := make([]string, 0)

	for field := range schemaType.Fields() {
		name, ok := field.Tag.Lookup("json")
		if !ok {
			return nil, fmt.Errorf("%s.%s 缺少 json 标签", schemaType, field.Name)
		}

		if name == "-" {
			continue
		}

		name, _, _ = strings.Cut(name, ",")
		if name == "" {
			return nil, fmt.Errorf("%s.%s JSON 字段名不能为空", schemaType, field.Name)
		}

		if _, exists := properties[name]; exists {
			return nil, fmt.Errorf("%s 存在重复 JSON 字段名: %s", schemaType, name)
		}

		desc, ok := field.Tag.Lookup("desc")
		if !ok {
			return nil, fmt.Errorf("%s.%s 缺少 description 标签，localTool 注册失败", schemaType, name)
		}

		typeStr := kindToJsonType(field.Type.Kind())
		if typeStr == "" {
			return nil, fmt.Errorf("%s.%s 缺少 类型反射错误: %s", schemaType, name, field.Type.Kind())
		}

		properties[name] = map[string]any{
			"type":        typeStr,
			"description": desc,
		}

		isRequired, ok := field.Tag.Lookup("required")
		if !ok {
			continue
		}
		isBool, err := strconv.ParseBool(isRequired)
		if err != nil {
			return nil, fmt.Errorf("%s.%s Required 标签书写错误: %s", schemaType, name, isRequired)
		}

		if isBool {
			required = append(required, name)
		}

	}

	parameters := map[string]any{
		"properties":           properties,
		"required":             required,
		"type":                 "object",
		"additionalProperties": false,
	}

	return parameters, nil

}
