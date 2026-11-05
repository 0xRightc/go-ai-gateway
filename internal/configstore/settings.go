package configstore

import (
	"errors"
	"fmt"
	"go-ai-gateway/internal/provider"
	"os"
	"path/filepath"

	"go.yaml.in/yaml/v4"
)

// noinspection SpellCheckingInspection
type remoteToolsDto struct {
	OpenWebui struct {
		Allow []string `yaml:"allow"`
	} `yaml:"openwebui_tools"`
}

type Settings struct {
	cfgPath       string
	FilterRoles   map[provider.Name]ModelPattern
	ClientERRCode map[provider.Name][]string
	RemoteTools   []string
}

func NewSettings(path string) (*Settings, error) {
	cfg := &Settings{
		cfgPath: filepath.Join(path, "runtime_config"),
	}

	if err := cfg.loadModelsRole("filter_models.yaml"); err != nil {
		return nil, err
	}

	if err := cfg.loadClientError("provider_err_code.yaml"); err != nil {
		return nil, err
	}

	if err := cfg.loadRemoteTools("remote_tool.yaml"); err != nil {
		return nil, err
	}

	return cfg, nil
}

func verifyFile(yamlPath string) error {
	info, err := os.Stat(yamlPath)
	if errors.Is(err, os.ErrNotExist) {
		template, ok := templates[filepath.Base(yamlPath)]
		if !ok {
			return fmt.Errorf("非法yaml配置文件名,检查文件后重试 %s\n", filepath.Base(yamlPath))
		}

		if err := os.MkdirAll(filepath.Dir(yamlPath), 0755); err != nil {
			return fmt.Errorf("创建配置目录失败: %w\n", err)
		}

		if err := os.WriteFile(yamlPath, []byte(template), 0644); err != nil {
			return fmt.Errorf("写入 YAML 模板失败: %w\n", err)

		}

		return fmt.Errorf("配置文件不存在，已创建模板: %s\n", yamlPath)
	}

	if err != nil {
		return fmt.Errorf("检查文件 %s\n 失败: %w\n", yamlPath, err)
	}

	if info.IsDir() {
		return fmt.Errorf("path: %s 非法路径,请检查后重建", yamlPath)
	}

	return nil

}

func (s *Settings) loadYAML[T any](path string, schema *T) error {
	yamlPath := filepath.Join(s.cfgPath, path)
	if err := verifyFile(yamlPath); err != nil {
		return err
	}

	dataBytes, err := os.ReadFile(yamlPath)
	if err != nil {
		return fmt.Errorf("yaml配置读取失败: %w", err)
	}

	err = yaml.Unmarshal(dataBytes, schema)
	if err != nil {
		return fmt.Errorf("yaml配置文件解析失败: %w", err)
	}

	return nil
}

func (s *Settings) loadModelsRole(path string) error {
	if err := s.loadYAML(path, &s.FilterRoles); err != nil {
		return err
	}
	if len(s.FilterRoles) == 0 {
		return fmt.Errorf("filter models config为空")
	}

	for _, name := range provider.All() {
		patterns, ok := s.FilterRoles[name]

		if !ok {
			return fmt.Errorf("provider %s 缺少模型白名单配置", name)
		}

		if len(patterns) == 0 {
			return fmt.Errorf("provider %s 的模型白名单为空", name)
		}
	}

	return nil

}

func (s *Settings) loadClientError(path string) error {
	// 合并内部默认错误码与 YAML 配置。
	// 内部默认值始终保留，YAML 仅补充额外错误码。
	// 使用 seen 对每个 Provider 独立去重，避免重复错误码。
	if err := s.loadYAML(path, &s.ClientERRCode); err != nil {
		return err
	}

	for name, defaults := range DefaultProviderErrors {
		seen := make(map[string]struct{})
		result := make([]string, 0)

		for _, code := range defaults {
			seen[code] = struct{}{}
			result = append(result, code)
		}

		for _, code := range s.ClientERRCode[name] {
			if _, ok := seen[code]; !ok {
				seen[code] = struct{}{}
				result = append(result, code)
			}
		}

		s.ClientERRCode[name] = result
	}

	return nil
}

func (s *Settings) loadRemoteTools(path string) error {
	var dto remoteToolsDto

	if err := s.loadYAML(path, &dto); err != nil {
		return err
	}

	if len(dto.OpenWebui.Allow) == 0 {
		// noinspection SpellCheckingInspection
		return fmt.Errorf("openwebui 远端工具 allow 不能为空")
	}

	s.RemoteTools = dto.OpenWebui.Allow

	return nil
}
