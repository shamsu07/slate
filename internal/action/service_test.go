package action

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

func TestMarshalAuditJSONTruncationStaysValidJSON(t *testing.T) {
	input := map[string]string{
		"content": string(make([]byte, maxAuditJSONBytes)),
	}

	got := marshalAuditJSON(input)
	if got == "" {
		t.Fatal("expected non-empty JSON")
	}

	var decoded map[string]any
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("marshalAuditJSON produced invalid JSON: %v", err)
	}
	if decoded["truncated"] != true {
		t.Fatalf("expected truncated marker, got %v", decoded["truncated"])
	}
	if _, ok := decoded["preview"]; !ok {
		t.Fatal("expected preview field")
	}
}

func TestStatusForPathError(t *testing.T) {
	if got := statusForPathError(state.ErrNotFound); got != "not_found" {
		t.Fatalf("statusForPathError(not found) = %q", got)
	}
	if got := statusForPathError(state.ErrPathInvalid); got != "invalid_path" {
		t.Fatalf("statusForPathError(invalid path) = %q", got)
	}
	if got := statusForPathError(ErrInvalid); got != "error" {
		t.Fatalf("statusForPathError(other) = %q", got)
	}
}

func TestCommandAllowed(t *testing.T) {
	if !commandAllowed("/usr/bin/go", []string{"go"}) {
		t.Fatal("expected basename allowlist match")
	}
	if commandAllowed("python", []string{"go", "git"}) {
		t.Fatal("expected command to be denied by allowlist")
	}
}

func TestValidateExecCwd(t *testing.T) {
	root := t.TempDir()
	inside := root
	outside := t.TempDir()

	if err := validateExecCwd(inside, []string{root}); err != nil {
		t.Fatalf("expected inside cwd to pass: %v", err)
	}
	err := validateExecCwd(outside, []string{root})
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("expected denied for outside cwd, got %v", err)
	}
}

func TestExecTimeoutCeiling(t *testing.T) {
	policy := config.ActionPolicy{MaxExecTimeoutMS: 100}
	if got := execTimeout(5000, policy); got != 100*time.Millisecond {
		t.Fatalf("expected 100ms exec timeout ceiling, got %v", got)
	}
	if got := execTimeout(50, policy); got != 50*time.Millisecond {
		t.Fatalf("expected requested timeout under ceiling, got %v", got)
	}
}

func TestHTTPTimeoutCeiling(t *testing.T) {
	policy := config.ActionPolicy{MaxHTTPTimeoutMS: 200}
	if got := httpTimeout(5000, policy); got != 200*time.Millisecond {
		t.Fatalf("expected 200ms http timeout ceiling, got %v", got)
	}
}

func TestExecRespectsActionPolicy(t *testing.T) {
	root := t.TempDir()
	svc := newTestService(t, config.Config{
		ActionPolicy: config.ActionPolicy{
			AllowedExecCommands: []string{"go"},
			AllowedExecRoots:    []string{root},
			MaxExecTimeoutMS:    100,
		},
	})

	if _, err := svc.Exec(ExecRequest{Command: "git", Args: []string{"status"}, Cwd: root}); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected git to be denied by allowlist, got %v", err)
	}

	outside := t.TempDir()
	if _, err := svc.Exec(ExecRequest{Command: "go", Args: []string{"env", "GOOS"}, Cwd: outside}); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected outside cwd to be denied, got %v", err)
	}

	result, err := svc.Exec(ExecRequest{
		Command:   "go",
		Args:      []string{"env", "GOOS"},
		Cwd:       root,
		TimeoutMS: 5000,
	})
	if err != nil {
		t.Fatalf("expected go env to succeed: %v", err)
	}
	if strings.TrimSpace(result.Stdout) == "" {
		t.Fatal("expected stdout from go env GOOS")
	}
}

func TestExecReturnsEffectiveCwdWhenOmitted(t *testing.T) {
	svc := newTestService(t, config.Config{})

	result, err := svc.Exec(ExecRequest{
		Command: "go",
		Args:    []string{"env", "GOOS"},
	})
	if err != nil {
		t.Fatalf("exec without cwd: %v", err)
	}

	wd, err := canonicalPath(".")
	if err != nil {
		t.Fatalf("resolve cwd: %v", err)
	}
	if result.Cwd != wd {
		t.Fatalf("expected effective cwd %q, got %q", wd, result.Cwd)
	}
}

func newTestService(t *testing.T, cfg config.Config) *Service {
	t.Helper()

	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	mem := memory.New(e)
	providers := map[string]provider.Provider{
		mem.Prefix(): mem,
	}
	v := vfs.New(e, "base", providers)
	return New(cfg, v, e)
}
