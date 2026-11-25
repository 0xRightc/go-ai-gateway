package provider

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"go.yaml.in/yaml/v4"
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

const (
	Openai   Name = "openai"
	Claude   Name = "claude"
	Gemini   Name = "gemini"
	Deepseek Name = "deepseek"
	Xai      Name = "xai"
)

var SupportedProvider = map[Name]struct{}{
	Openai:   {},
	Claude:   {},
	Gemini:   {},
	Xai:      {},
	Deepseek: {},
}

func All() []Name {
	return slices.Collect(maps.Keys(SupportedProvider))
}
