package configstore

import (
	"errors"
	"fmt"
	"go-ai-gateway/internal/provider"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

type Settings struct {
	cfgPath      string
	GlobalConfig GlobalConfig
}

func NewSettings(path string, rawKeyMap map[string]string) (*Settings, error) {
	cfg := &Settings{
		cfgPath: filepath.Join(path, "runtime_config"),
	}

	if err := cfg.loadGlobalConfig(); err != nil {
		return nil, err
	}

	if err := cfg.validateKey(rawKeyMap); err != nil {
		return nil, err
	}

	return cfg, nil
}

func (s *Settings) loadGlobalConfig() error {
	configPath := filepath.Join(s.cfgPath, "settings_config.yaml")
	_, err := os.Stat(configPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
				return fmt.Errorf("create config directory: %w", err)
			}

			if err := os.WriteFile(configPath, settingsTemplate, 0644); err != nil {
				return fmt.Errorf("write config: %w", err)
			}

			return fmt.Errorf("%q has been initialized; "+
				"please read it and fill it out strictly as required", configPath)
		}
		return err
	}

	dataBytes, err := os.ReadFile(configPath)
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(dataBytes, &s.GlobalConfig); err != nil {
		return err
	}

	return nil
}

func ValidateState(name provider.Name, config ProviderConfig) error {
	if (config.StateTTLDays == nil) != (config.StateRetentionDays == nil) {
		return fmt.Errorf("both state fields must be configured together")
	}

	if !name.SupportsStateful() &&
		(config.StateTTLDays != nil || config.StateRetentionDays != nil) {

		return fmt.Errorf(
			"provider %q does not support state configuration", name,
		)
	}

	if config.StateTTLDays == nil {
		return nil
	}

	TTL := *config.StateTTLDays
	Retention := *config.StateRetentionDays

	switch {
	case (TTL == 0 || TTL >= 100) || (Retention == 0 || Retention >= 100):
		return fmt.Errorf("the valid range for `state_ttl_days` and `state_retention_days` is 1–99")

	case TTL >= Retention:
		return fmt.Errorf("state_ttl_days must be less than state_retention_days")

	}

	return nil

}

func (s *Settings) validateKey(keyMap map[string]string) error {
	for name, value := range keyMap {
		if name == "gateway" {
			s.GlobalConfig.Server.GatewayKey = value
			continue
		}

		providerName := provider.Name(name)
		if !providerName.IsSupported() {
			return fmt.Errorf("provider %q is not supported", name)
		}

		switch provider.SupportedProvider[providerName] {
		case provider.WebSearch:
			if s.GlobalConfig.WebSearch.Name != providerName {
				continue
			}

			s.GlobalConfig.WebSearch.ApiKey = value

		case provider.LLM:
			providerConfig, ok := s.GlobalConfig.ProviderMap[providerName]
			if !ok {
				continue
			}

			providerConfig.ApiKey = value
			s.GlobalConfig.ProviderMap[providerName] = providerConfig
		}

	}

	if s.GlobalConfig.Server.GatewayKey == "" {
		return fmt.Errorf("gateway key is required")
	}

	if s.GlobalConfig.WebSearch.Name != "" {
		if provider.SupportedProvider[s.GlobalConfig.WebSearch.Name] != provider.WebSearch {
			return fmt.Errorf("invalid web search provider")
		}

		if s.GlobalConfig.WebSearch.ApiKey == "" ||
			s.GlobalConfig.WebSearch.BaseURL == "" {
			return fmt.Errorf("web search Incomplete configuration")
		}
	}

	for name, value := range s.GlobalConfig.ProviderMap {
		if provider.SupportedProvider[name] != provider.LLM {
			return fmt.Errorf("provider %q is not an LLM provider", name)
		}

		if name == provider.Claude && value.MaxOutputTokens == nil {
			return fmt.Errorf("provider %q requires max_output_tokens", name)
		}

		if value.MaxOutputTokens != nil && *value.MaxOutputTokens < 8192 {
			return fmt.Errorf("provider %q: max_output_tokens must be at least 8192", name)
		}

		if value.BaseURL == "" || value.ApiKey == "" {
			return fmt.Errorf("provider %q Incomplete configuration", name)
		}

		if err := ValidateState(name, value); err != nil {
			return fmt.Errorf("provider %q invalid state configuration: %w", name, err)
		}

	}

	return nil
}

func (s *Settings) GetDenyTools() []string {
	return s.GlobalConfig.FrontEnd.DenyTools
}

func (s *Settings) GetProviderConfig(name provider.Name) ProviderConfig {
	return s.GlobalConfig.ProviderMap[name]
}

func (s *Settings) GetAddr() string {
	return s.GlobalConfig.Server.Addr()
}

func (s *Settings) GetFrontEnd() FrontEndConfig {
	return s.GlobalConfig.FrontEnd
}

func (s *Settings) GetWebSearch() WebSearchConfig {
	return s.GlobalConfig.WebSearch
}
