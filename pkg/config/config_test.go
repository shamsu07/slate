package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadRejectsUnknownFields(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ConfigFileName)
	if err := os.WriteFile(path, []byte(`{"slate_dir":"`+dir+`","bogus":true}`), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := Load(dir); err == nil {
		t.Fatal("expected Load to reject unknown fields")
	}
}

func TestSaveAndLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig()
	cfg.SlateDir = dir
	cfg.AllowExecActions = true
	cfg.AllowHTTPActions = true
	cfg.ActionPolicy = ActionPolicy{
		AllowedExecCommands: []string{"go"},
		AllowedExecRoots:    []string{dir},
		MaxExecTimeoutMS:    1234,
		MaxHTTPTimeoutMS:    5678,
	}

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !loaded.AllowExecActions || !loaded.AllowHTTPActions {
		t.Fatalf("expected action flags to persist, got %+v", loaded)
	}
	if len(loaded.ActionPolicy.AllowedExecCommands) != 1 || loaded.ActionPolicy.AllowedExecCommands[0] != "go" {
		t.Fatalf("unexpected exec allowlist: %+v", loaded.ActionPolicy)
	}
}
