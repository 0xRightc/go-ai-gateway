package configstore

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

type WebProvider string

const (
	Brave WebProvider = "brave"
)

func (w *WebProvider) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
		return fmt.Errorf("frontend name must be a string")
	}

	name := strings.TrimSpace(strings.ToLower(node.Value))
	if name == "" {
		return fmt.Errorf("empty WebProvider")
	}

	webName := WebProvider(name)
	if !webName.IsSupported() {
		return fmt.Errorf("unsupported web provider name: %q", name)
	}
	*w = webName
	return nil
}

var supportedWebProvider = map[WebProvider]struct{}{
	Brave: {},
}

func (w *WebProvider) IsSupported() bool {
	_, ok := supportedWebProvider[*w]
	return ok
}
