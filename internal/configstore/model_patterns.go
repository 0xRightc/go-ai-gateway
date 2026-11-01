package configstore

import (
	"fmt"
	"regexp"

	"go.yaml.in/yaml/v4"
)

type ModelPattern []*regexp.Regexp

func (m *ModelPattern) UnmarshalYaml(node *yaml.Node) error {
	var patterns []string

	if err := node.Decode(&patterns); err != nil {
		return err
	}

	compiled := make(ModelPattern, 0, len(patterns))

	for _, pattern := range patterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return fmt.Errorf("正则 %q 编译失败: %w", pattern, err)
		}

		compiled = append(compiled, re)
	}

	*m = compiled

	return nil
}
