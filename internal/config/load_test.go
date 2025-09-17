package config

import (
	"path/filepath"
	"testing"
	"time"
)

func TestLoadExampleConfig(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.toml")
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() returned error: %v", err)
	}

	if cfg.App.Name != "midas-price-alerts" {
		t.Fatalf("unexpected app name: %s", cfg.App.Name)
	}

	expected := 15 * time.Second
	if cfg.App.PollInterval != expected {
		t.Fatalf("poll interval mismatch: got %s want %s", cfg.App.PollInterval, expected)
	}

	if len(cfg.RPC.Endpoints) != 7 {
		t.Fatalf("expected 7 rpc endpoints, got %d", len(cfg.RPC.Endpoints))
	}

	if len(cfg.Projects) == 0 {
		t.Fatal("no projects loaded")
	}

	proj := cfg.Projects[0]
	if len(proj.Oracles) != 4 {
		t.Fatalf("expected 4 oracles in first project, got %d", len(proj.Oracles))
	}
}
