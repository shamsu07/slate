package fileutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWritePrivateFile(t *testing.T) {
	target := filepath.Join(t.TempDir(), "config.json")
	if err := WritePrivateFile(target, []byte("hello")); err != nil {
		t.Fatalf("WritePrivateFile: %v", err)
	}

	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("unexpected file contents: %q", data)
	}

	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Mode().Perm() != 0600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}
}

func TestDecodeJSONStrictRejectsUnknownFields(t *testing.T) {
	var payload struct {
		Name string `json:"name"`
	}
	if err := DecodeJSONStrict([]byte(`{"name":"slate","bogus":true}`), &payload); err == nil {
		t.Fatal("expected unknown field error")
	}
}
