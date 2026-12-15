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
	// If no model filter regexes are configured, all models are allowed.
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
		return fmt.Errorf("model %s is not in the gateway allowlist", model)
	}

	return nil
}
