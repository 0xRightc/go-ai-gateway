package configstore

import (
	"fmt"
	"go-ai-gateway/internal/provider"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"
)

type Server struct {
	Host       string `yaml:"host"`
	Port       int64  `yaml:"port"`
	EnableMCP  bool   `yaml:"EnableMCP"`
	GatewayKey string `yaml:"-"`
}

type SnapServer Server

func (server *Server) UnmarshalYAML(node *yaml.Node) error {
	if err := node.Decode((*SnapServer)(server)); err != nil {
		return err
	}

	if strings.TrimSpace(server.Host) == "" {
		return fmt.Errorf("host must not be empty")
	}

	if server.Port <= 0 || server.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}

	return nil
}
func (server *Server) Addr() string {
	return net.JoinHostPort(server.Host, strconv.FormatInt(server.Port, 10))
}

type FrontEndConfig struct {
	Name      FrontEndName `yaml:"name"`
	DenyTools []string     `yaml:"deny_tools"`
}

type WebSearchConfig struct {
	Name    provider.Name `yaml:"name"`
	BaseURL string        `yaml:"base_url"`

	MaxResults    *int64 `yaml:"max_results"`
	MaxCharsTotal *int64 `yaml:"max_chars_total"`

	ApiKey string `yaml:"-"`
}

type ModelPattern []*regexp.Regexp

func (m *ModelPattern) UnmarshalYAML(node *yaml.Node) error {
	pattern := make([]string, 0)
	if err := node.Decode(&pattern); err != nil {
		return err
	}

	Compile := make([]*regexp.Regexp, 0)
	for _, val := range pattern {
		re, err := regexp.Compile(val)
		if err != nil {
			return fmt.Errorf("invalid model pattern %q: %w", val, err)
		}
		Compile = append(Compile, re)
	}

	*m = Compile
	return nil
}

type CacheControl string

func (c *CacheControl) UnmarshalYAML(node *yaml.Node) error {
	var scalar string

	if err := node.Decode(&scalar); err != nil {
		return fmt.Errorf("invalid cache control: %w", err)
	}
	scalar = strings.ToLower(scalar)

	if scalar != "5m" && scalar != "1h" {
		return fmt.Errorf("invalid cache control: %q", scalar)
	}

	*c = CacheControl(scalar)

	return nil
}

type ProviderConfig struct {
	BaseURL             string `yaml:"base_url"`
	EnableInternalTools bool   `yaml:"EnableInternalTools"`

	NativeToolList []string `yaml:"NativeTools"`

	Models    ModelPattern `yaml:"models"`
	ErrorCode []string     `yaml:"error_code"`

	StateTTLDays       *uint64 `yaml:"state_ttl_days"`
	StateRetentionDays *uint64 `yaml:"state_retention_days"`
	MaxOutputTokens    *uint64 `yaml:"max_output_tokens"`

	CacheControl CacheControl `yaml:"cache_control"`

	ApiKey  string      `yaml:"-"`
	Headers http.Header `yaml:"-"`
}
type SnapProviderConfig ProviderConfig

func (p *ProviderConfig) UnmarshalYAML(node *yaml.Node) error {
	if err := node.Decode((*SnapProviderConfig)(p)); err != nil {
		return err
	}
	if strings.TrimSpace(p.BaseURL) == "" {
		return fmt.Errorf("base URL must not be empty")
	}

	if len(p.NativeToolList) != 0 && p.EnableInternalTools {
		return fmt.Errorf("internal tools and native tools are mutually exclusive")
	}

	return nil
}

type GlobalConfig struct {
	Server      Server                           `yaml:"server"`
	FrontEnd    FrontEndConfig                   `yaml:"frontend"`
	WebSearch   WebSearchConfig                  `yaml:"web_search"`
	ProviderMap map[provider.Name]ProviderConfig `yaml:"provider"`
}

func validateGlobalConfig(global *GlobalConfig) error {
	switch {
	case global == nil:
		return fmt.Errorf("global config is nil")

	case global.Server.Host == "":
		return fmt.Errorf("settings_config: server.host is required")

	case global.Server.Port == 0:
		return fmt.Errorf("settings_config: server.port is required")

	case global.FrontEnd.Name == "":
		return fmt.Errorf("settings_config: frontend.name is required")

	case len(global.ProviderMap) == 0:
		return fmt.Errorf("settings_config: at least one provider is required")
	}

	if global.Server.EnableMCP {
		for name, cfg := range global.ProviderMap {
			if cfg.EnableInternalTools {
				return fmt.Errorf(
					"MCP and internal tools are mutually exclusive: provider %q",
					name,
				)
			}
		}
	}

	return nil

}

type SnapGlobalConfig GlobalConfig

func (c *GlobalConfig) UnmarshalYAML(node *yaml.Node) error {
	if err := node.Decode((*SnapGlobalConfig)(c)); err != nil {
		return fmt.Errorf("invalid global config: %w", err)
	}

	return validateGlobalConfig(c)
}
