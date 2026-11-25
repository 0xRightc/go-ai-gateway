package configstore

import (
	"fmt"
	"strings"

	"go.yaml.in/yaml/v4"
)

type FrontEndName string

func (f *FrontEndName) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode || node.ShortTag() != "!!str" {
		return fmt.Errorf("frontend name must be a string")
	}

	name := strings.TrimSpace(strings.ToLower(node.Value))
	if name == "" {
		return fmt.Errorf("empty frontend name")
	}

	feName := FrontEndName(name)
	if !feName.IsSupported() {
		return fmt.Errorf("unsupported frontend name: %q", name)
	}
	*f = feName
	return nil
}

const (
	OpenWebui FrontEndName = "openwebui"
	LibreChat FrontEndName = "librechat"
)

func (f *FrontEndName) IsSupported() bool {
	_, ok := SupportedFrontends[*f]
	return ok
}

var SupportedFrontends = map[FrontEndName]struct{}{
	OpenWebui: {},
	LibreChat: {},
}
