package provider

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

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
