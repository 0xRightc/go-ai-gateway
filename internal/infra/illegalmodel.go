package infra

import (
	"fmt"
	"go-ai-gateway/internal/configstore"
	"go-ai-gateway/internal/provider"
	"regexp"
	"slices"
)

func VerifyIllegalModel(
	model string,
	name provider.Name,
	filterRoles map[provider.Name]configstore.ModelPattern,
) error {
	if model == "" {
		return fmt.Errorf("model cannot be empty")
	}

	filter, ok := filterRoles[name]
	if !ok || len(filter) == 0 {
		return fmt.Errorf("provider %s 未配置模型白名单", name)
	}

	isAllowed := slices.ContainsFunc(filter, func(re *regexp.Regexp) bool {
		return re.MatchString(model)
	})

	if !isAllowed {
		return fmt.Errorf("model %s 不在 Gateway 白名单中", model)
	}

	return nil
}
