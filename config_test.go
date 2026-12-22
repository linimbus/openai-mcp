package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigStorePersistsPrivateConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	store, err := NewConfigStore(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		BaseURL: " https://example.com/v1 ",
		APIKey:  "secret-test-key",
		Models:  []ModelConfig{{ID: " gpt-test ", Description: "  Summarize text  "}},
	}
	if err := store.Save(cfg); err != nil {
		t.Fatal(err)
	}
	loaded, err := NewConfigStore(path)
	if err != nil {
		t.Fatal(err)
	}
	got := loaded.Get()
	if got.BaseURL != "https://example.com/v1" || got.APIKey != "secret-test-key" {
		t.Fatalf("unexpected persisted config: %#v", got)
	}
	if len(got.Models) != 1 || got.Models[0].ID != "gpt-test" || got.Models[0].Description != "Summarize text" {
		t.Fatalf("model values were not normalized: %#v", got.Models)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
}

func TestValidateConfigRejectsToolNameCollisions(t *testing.T) {
	cfg := Config{
		BaseURL: "https://example.com/v1",
		Models: []ModelConfig{
			{ID: "model one"},
			{ID: "model@one"},
		},
	}
	if err := validateConfig(cfg); err == nil || !strings.Contains(err.Error(), "重复") {
		t.Fatalf("validateConfig() error = %v, want tool-name collision", err)
	}
}
