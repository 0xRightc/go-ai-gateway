package provider

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

/*
Provider Integration Checklist

When adding a new provider, review the following:

  1. provider
     - Register the provider name.
     - Update capability declarations.
     - Update reasoning gear mappings (effort_gear.go, etc.).

  2. routers
     - Register the responses endpoint.
     - Register the models endpoint.
     - Verify provider bindings and upstream API paths.

  3. services
     - Register the adapter in AdapterMapping.

  4. providerRunner
     - Register the response transform in TransformMapping.

  5. compatbody (Responses-compatible providers only)
     - Register the request factory in CompatRequestMapping.

  6. Native tools (if supported)
     - Register provider-native tool definitions.

  7. Configuration
     - Update the provider configuration template.
     - Update supported model filtering patterns.
*/

type Capability uint8

const (
	LLM Capability = iota + 1
	WebSearch
)

type Name string

func (n *Name) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
		return fmt.Errorf("invalid provider name")
	}

	name := strings.TrimSpace(strings.ToLower(node.Value))
	if name == "" {
		return fmt.Errorf("empty provider name")
	}
	providerName := Name(name)
	if !providerName.IsSupported() {
		return fmt.Errorf("unsupported provider. name: %q", name)
	}

	*n = providerName
	return nil
}

func (n *Name) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	var name string

	if dec.PeekKind() != '"' {
		return fmt.Errorf("invalid provider name")
	}

	if err := json.UnmarshalDecode(dec, &name); err != nil {
		return fmt.Errorf("invalid provider name: %w", err)
	}

	name = strings.TrimSpace(strings.ToLower(name))
	if name == "" {
		return fmt.Errorf("empty provider name")
	}

	providerName := Name(name)
	if !providerName.IsSupported() {
		return fmt.Errorf("unsupported provider. name: %q", name)
	}

	*n = providerName

	return nil
}

func (n *Name) IsSupported() bool {
	_, ok := SupportedProvider[*n]
	return ok
}

func (n *Name) SupportsStateful() bool {
	switch *n {
	case Gemini, Openai, Xai:
		return true
	default:
		return false
	}
}

const (
	Parallel Name = "parallel"
	Openai   Name = "openai"
	Claude   Name = "claude"
	Gemini   Name = "gemini"
	Deepseek Name = "deepseek"
	Xai      Name = "xai"
)

var SupportedProvider = map[Name]Capability{
	Parallel: WebSearch,
	Openai:   LLM,
	Claude:   LLM,
	Gemini:   LLM,
	Xai:      LLM,
	Deepseek: LLM,
}

func AllLLM() []Name {
	list := make([]Name, 0)
	for name, value := range SupportedProvider {
		if value == WebSearch {
			continue
		}
		list = append(list, name)
	}
	return list
}
