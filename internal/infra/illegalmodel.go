package infra

import (
	"fmt"
	"go-ai-gateway/internal/configstore"
	"regexp"
	"slices"
)

func VerifyIllegalModel(
	model string,
	ProviderMap configstore.ProviderConfig,
) error {
	// 若未配置models 过滤正则得情况下,此处与models过滤皆为全量释放
	if model == "" {
		return fmt.Errorf("model cannot be empty")
	}

	filter := ProviderMap.Models
	if len(filter) == 0 {
		return nil
	}

	isAllowed := slices.ContainsFunc(filter, func(re *regexp.Regexp) bool {
		return re.MatchString(model)
	})

	if !isAllowed {
		return fmt.Errorf("model %s 不在 Gateway 白名单中", model)
	}

	return nil
}
