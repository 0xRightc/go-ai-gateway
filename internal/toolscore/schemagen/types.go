package schemagen

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
)

type FieldMeta struct {
	Type        string
	Name        string
	Nullable    bool
	Description string
}

func (fm FieldMeta) MarshalJSONTo(enc *jsontext.Encoder) error {
	if fm.Type == "" {
		return fmt.Errorf("type is required")
	}

	var typeData any
	if fm.Nullable {
		typeData = []string{fm.Type, "null"}
	} else {
		typeData = fm.Type
	}

	return json.MarshalEncode(enc, typeData)
}

type JSONSchema struct {
	Type        FieldMeta             `json:"type"`
	Description string                `json:"description,omitzero"`
	Properties  map[string]JSONSchema `json:"properties,omitzero"`
	Enum        []any                 `json:"enum,omitzero"`
	Items       *JSONSchema           `json:"items,omitzero"`
	Required    []string              `json:"required,omitzero"`
	Addition    *bool                 `json:"additionalProperties,omitzero"`
}

var reflectToJSON = map[reflect.Kind]string{
	reflect.String: "string",
	reflect.Bool:   "boolean",

	reflect.Int:    "integer",
	reflect.Int8:   "integer",
	reflect.Int16:  "integer",
	reflect.Int32:  "integer",
	reflect.Int64:  "integer",
	reflect.Uint:   "integer",
	reflect.Uint8:  "integer",
	reflect.Uint16: "integer",
	reflect.Uint32: "integer",
	reflect.Uint64: "integer",

	reflect.Float32: "number",
	reflect.Float64: "number",

	reflect.Struct: "object",
	reflect.Map:    "object",

	reflect.Slice: "array",
	reflect.Array: "array",
}
