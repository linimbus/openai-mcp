package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type ModelConfig struct {
	ID          string `json:"id"`
	Description string `json:"description"`
}

type Config struct {
	BaseURL string        `json:"base_url"`
	APIKey  string        `json:"api_key"`
	Models  []ModelConfig `json:"models"`
}

type ConfigStore struct {
	mu   sync.RWMutex
	path string
	cfg  Config
}

func NewConfigStore(path string) (*ConfigStore, error) {
	store := &ConfigStore{path: path, cfg: Config{Models: []ModelConfig{}}}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(data, &store.cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if store.cfg.Models == nil {
		store.cfg.Models = []ModelConfig{}
	}
	return store, nil
}

func (s *ConfigStore) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.cfg
	cfg.Models = append([]ModelConfig{}, cfg.Models...)
	return cfg
}

func (s *ConfigStore) Save(cfg Config) error {
	cfg.BaseURL = strings.TrimSpace(cfg.BaseURL)
	for i := range cfg.Models {
		cfg.Models[i].ID = strings.TrimSpace(cfg.Models[i].ID)
		cfg.Models[i].Description = strings.TrimSpace(cfg.Models[i].Description)
	}
	if err := validateConfig(cfg); err != nil {
		return err
	}
	if cfg.Models == nil {
		cfg.Models = []ModelConfig{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create config file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return fmt.Errorf("secure config file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("write config file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("sync config file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close config file: %w", err)
	}
	if err := os.Rename(tmpName, s.path); err != nil {
		return fmt.Errorf("replace config file: %w", err)
	}
	s.cfg = cfg
	return nil
}

func validateConfig(cfg Config) error {
	baseURL := strings.TrimSpace(cfg.BaseURL)
	if baseURL == "" {
		return errors.New("请填写 OpenAI 兼容 API 地址")
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("API 地址必须是有效的 HTTP 或 HTTPS URL")
	}
	seen := make(map[string]bool, len(cfg.Models))
	toolNames := make(map[string]bool, len(cfg.Models))
	for _, model := range cfg.Models {
		id := strings.TrimSpace(model.ID)
		if id == "" {
			return errors.New("模型 ID 不能为空")
		}
		if seen[id] {
			return fmt.Errorf("模型 ID 重复：%s", id)
		}
		seen[id] = true
		toolName := modelToolName(id)
		if toolName == "openai_list_models" || toolNames[toolName] {
			return fmt.Errorf("模型 %s 生成了重复或保留的 MCP 工具名：%s", id, toolName)
		}
		toolNames[toolName] = true
		if len(model.Description) > 4000 {
			return fmt.Errorf("模型 %s 的功能说明不能超过 4000 个字符", id)
		}
	}
	return nil
}
