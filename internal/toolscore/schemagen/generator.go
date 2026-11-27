package schemagen

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

/*
Package schemagen 是 GAI (Go AI Gateway) 内部的工具参数 Schema 生成模块。

该模块基于 Go 类型反射与 Struct Tag，递归构建面向 AI Function
Calling 协议的 JSON Schema，而非通用 JSON Schema 生成器。

设计上优先考虑 OpenAI、Gemini 等 AI Provider 的协议约束及实际
业务需求，而非完整覆盖 JSON Schema 标准或 Go 类型系统。

设计约定：
  - 仅支持明确纳入内部协议的类型，不保证支持所有 Go 类型。
  - 不支持的类型直接返回错误，不进行隐式转换或语义降级。
  - Struct Tag 仅作用于当前字段，不向递归子节点传播。
  - 数组元素节点默认不可为 null，且不独立提取字段元信息。
  - Nullable 与 Required 相互独立，允许 null 不代表允许字段缺失。
  - 所有 Object 节点均禁止额外属性，以满足 Strict Schema 约束。

模块仅负责工具参数 Schema 树的构建，不负责完整 Function Tool
协议的封装。工具名称、工具描述、strict 及其他 Provider 特有字段，
均由上层模块负责。

当前实现有意收窄 Schema 的表达能力，其目标是充分满足 GAI 的
工具调用需求，而非追求标准协议的完整实现。

除非存在明确的业务需求，否则不应为潜在的类型或协议能力提前扩展。
*/

func ExtractMeta(field reflect.StructField) (FieldMeta, error) {
	objKey, ok := field.Tag.Lookup("json")
	if !ok {
		return FieldMeta{}, fmt.Errorf("json tag not found in field %q", field.Tag)
	}

	objKey, _, _ = strings.Cut(objKey, ",")
	if strings.TrimSpace(objKey) == "" {
		return FieldMeta{}, fmt.Errorf("json tag not found in field %q", field.Tag)
	}

	if objKey == "-" {
		return FieldMeta{Name: objKey}, nil
	}

	desc, ok := field.Tag.Lookup("desc")
	if !ok {
		return FieldMeta{}, fmt.Errorf("description tag not found in field %q", field.Tag)
	}

	var isNullable bool
	nullable, ok := field.Tag.Lookup("nullable")
	if ok {
		var err error
		isNullable, err = strconv.ParseBool(nullable)
		if err != nil {
			return FieldMeta{}, fmt.Errorf("invalid nullable value %q for field %q", nullable, field.Tag)
		}
	}

	return FieldMeta{
		Name:        objKey,
		Nullable:    isNullable,
		Description: desc,
	}, nil
}

func SliceEU(filedType reflect.Type) (JSONSchema, error) {
	elemType := filedType.Elem()
	schema, err := DispatcherUnit(elemType)
	if err != nil {
		return JSONSchema{}, err
	}

	return JSONSchema{
		Items: &schema,
	}, nil
}

func DispatcherUnit(fieldType reflect.Type) (JSONSchema, error) {
	switch fieldType.Kind() {
	case reflect.String, reflect.Bool, reflect.Int, reflect.Int64,
		reflect.Int32, reflect.Int8, reflect.Int16, reflect.Uint,
		reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		jsonType, ok := reflectToJSON[fieldType.Kind()]
		if !ok {
			return JSONSchema{}, fmt.Errorf("unsupported type %q", fieldType.Kind())
		}

		return JSONSchema{Type: FieldMeta{Type: jsonType}}, nil

	case reflect.Struct:
		return ExecutionUnit(fieldType)

	case reflect.Slice, reflect.Array:
		schema, err := SliceEU(fieldType)
		if err != nil {
			return JSONSchema{}, err
		}
		schema.Type.Type = "array"
		return schema, nil

	default:
		return JSONSchema{}, fmt.Errorf(
			"unsupported schema type %q (kind: %s)",
			fieldType.String(), fieldType.Kind(),
		)
	}
}

func ExecutionUnit(instanceType reflect.Type) (JSONSchema, error) {
	properties := make(map[string]JSONSchema)
	required := make([]string, 0)

	for field := range instanceType.Fields() {
		fieldMeta, err := ExtractMeta(field)
		if err != nil {
			return JSONSchema{}, err
		}
		if fieldMeta.Name == "-" {
			continue
		}

		schema, err := DispatcherUnit(field.Type)
		if err != nil {
			return JSONSchema{}, err
		}

		schema.Description = fieldMeta.Description
		schema.Type.Nullable = fieldMeta.Nullable
		schema.Type.Description = fieldMeta.Description

		properties[fieldMeta.Name] = schema

		required = append(required, fieldMeta.Name)

	}

	return JSONSchema{
		Type: FieldMeta{
			Type: "object",
		},
		Properties: properties,
		Required:   required,
		Addition:   new(false),
	}, nil
}

func SchemaHandler(instanceType reflect.Type) (JSONSchema, error) {
	if instanceType == nil {
		return JSONSchema{}, fmt.Errorf("schema type is nil")
	}

	if instanceType.Kind() != reflect.Struct {
		return JSONSchema{}, fmt.Errorf(
			"expected struct, got %s", instanceType.Kind(),
		)
	}

	return ExecutionUnit(instanceType)
}
