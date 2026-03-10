package mountapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/shxms/slate/pkg/config"
)

func TestLoadPathRejectsUnknownFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.json")
	body := `{
  "version": 1,
  "name": "demo",
  "kind": "rest",
  "base_url": "https://api.example.com",
  "resources": [
    {
      "path": "items/{id}",
      "remote_path": "/items/{id}",
      "bogus": true
    }
  ]
}`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	if _, err := LoadPath(path); err == nil {
		t.Fatal("expected strict manifest decode failure")
	}
}

func TestSaveAndLoadManifestRoundTrip(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.SlateDir = t.TempDir()

	manifest := Manifest{
		Version: 1,
		Name:    "demo",
		Kind:    "rest",
		BaseURL: "https://api.example.com",
		Resources: []Resource{
			{
				Path:       "items/{id}",
				RemotePath: "/items/{id}",
			},
		},
	}

	if err := Save(cfg, manifest); err != nil {
		t.Fatalf("Save: %v", err)
	}
	loaded, err := Load(cfg, "demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if loaded.Name != manifest.Name || loaded.BaseURL != manifest.BaseURL {
		t.Fatalf("unexpected round-trip manifest: %+v", loaded)
	}
}
