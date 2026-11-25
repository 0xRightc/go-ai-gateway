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

func (s *Settings) validateKey(keyMap map[string]string) error {
	for name, value := range keyMap {
		if name == "gateway" || name == "gateway_key" {
			s.GlobalConfig.Server.GatewayKey = value
			continue
		}

		providerName := provider.Name(name)
		if !providerName.IsSupported() {
			return fmt.Errorf("provider %q is not supported", name)
		}

		providerConfig, ok := s.GlobalConfig.ProviderMap[providerName]
		if !ok {
			continue
		}

		providerConfig.ApiKey = value
		s.GlobalConfig.ProviderMap[providerName] = providerConfig

	}

	if s.GlobalConfig.Server.GatewayKey == "" {
		return fmt.Errorf("gateway key is required")
	}

	for name, value := range s.GlobalConfig.ProviderMap {
		if value.BaseURL == "" || value.ApiKey == "" {
			return fmt.Errorf("provider %q Incomplete configuration", name)
		}
	}

	return nil
}

func (s *Settings) AllowTools() []string {
	return s.GlobalConfig.FrontEnd.AllowTools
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
