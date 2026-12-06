package toolruntime

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"go-ai-gateway/internal/toolruntime/schemagen"
	"reflect"
	"time"
)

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

func init() {
	registerTool(GetTime{})
}
