package schemagen

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

/*
Package schemagen is an internal module for generating tool-parameter
schemas in GAI (Go AI Gateway).

Based on Go type reflection and struct tags, the module recursively builds
JSON Schema for AI Function Calling protocols. It is not a general-purpose
JSON Schema generator.

The design prioritizes the protocol constraints and practical requirements
of AI providers such as OpenAI and Gemini, rather than full coverage of the
JSON Schema standard or the Go type system.

Design conventions:
  - Only types explicitly included in the internal protocol are supported;
    support for all Go types is not guaranteed.
  - Unsupported types return an error directly, with no implicit conversion
    or semantic fallback.
  - Struct tags apply only to the current field and are not propagated to
    recursively generated child nodes.
  - Array element nodes are non-nullable by default and do not independently
    extract field metadata.
  - Nullable and Required are independent: allowing null does not mean a
    field may be omitted.
  - All Object nodes disallow additional properties to satisfy strict-schema
    requirements.

  - Enum constraints are supported only for scalar field types.
  Enum values are parsed according to the underlying Go kind
  and numeric bit size of the field.
  - Enum values are comma-separated, with surrounding whitespace
  trimmed and empty entries ignored.
  - Duplicate enum values are rejected after type conversion.
  - Nullable fields with enum constraints automatically include
  JSON null as an allowed enum value.
  - Non-finite floating-point values are not supported.

This module is responsible only for building the tool-parameter schema tree.
It does not construct the complete Function Tool protocol. Tool names,
descriptions, strict mode, and other provider-specific fields are handled
by higher-level modules.

The schema's expressive power is intentionally limited to meet GAI's tool
calling requirements, rather than to provide a complete implementation of
the standard protocol.

Do not add support for potential types or protocol capabilities in advance
unless there is a clear business need.
*/

func ExtractEnum(kind reflect.StructField) ([]any, error) {
	var result []any
	enum, ok := kind.Tag.Lookup("enum")
	if !ok {
		return result, nil
	}

	for e := range strings.SplitSeq(enum, ",") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}

		var newE any

		switch kind.Type.Kind() {
		case reflect.String:
			newE = e

		case reflect.Int, reflect.Int8, reflect.Int16,
			reflect.Int32, reflect.Int64:
			data, err := strconv.ParseInt(e, 10, kind.Type.Bits())
			if err != nil {
				return nil, err
			}
			newE = data

		case reflect.Uint, reflect.Uint8, reflect.Uint16,
			reflect.Uint32, reflect.Uint64:
			data, err := strconv.ParseUint(e, 10, kind.Type.Bits())
			if err != nil {
				return nil, err
			}
			newE = data

		case reflect.Float32, reflect.Float64:
			data, err := strconv.ParseFloat(e, kind.Type.Bits())
			if err != nil {
				return nil, err
			}

			if math.IsNaN(data) || math.IsInf(data, 0) {
				return nil, fmt.Errorf("invalid enum number %q", e)
			}

			newE = data

		case reflect.Bool:
			data, err := strconv.ParseBool(e)
			if err != nil {
				return nil, err
			}
			newE = data

		default:
			return nil, fmt.Errorf("invalid enum value %s", enum)
		}

		if slices.Contains(result, newE) {
			return nil, fmt.Errorf("duplicate enum value %q", e)
		}

		result = append(result, newE)
	}

	return result, nil
}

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

		enumData, err := ExtractEnum(field)
		if err != nil {
			return JSONSchema{}, err
		}

		if fieldMeta.Nullable && len(enumData) > 0 {
			enumData = append(enumData, nil)
		}

		schema, err := DispatcherUnit(field.Type)
		if err != nil {
			return JSONSchema{}, err
		}

		schema.Description = fieldMeta.Description
		schema.Type.Nullable = fieldMeta.Nullable
		schema.Type.Description = fieldMeta.Description
		schema.Enum = enumData

		properties[fieldMeta.Name] = schema

		// This follows the OpenAI specification, not the JSON Schema standard.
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
