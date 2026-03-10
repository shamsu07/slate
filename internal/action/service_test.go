package action

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	goPath, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("look path go: %v", err)
	}
	if !commandAllowed(resolveExecCommandIdentity(goPath), []string{"go"}) {
		t.Fatal("expected resolved allowlist match")
	}

	rogue := copyCurrentExecutable(t, "go"+filepath.Ext(goPath))
	if commandAllowed(resolveExecCommandIdentity(rogue), []string{"go"}) {
		t.Fatal("expected copied executable to be denied when only go is allowlisted")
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
		AllowExecActions: true,
		ActionPolicy: config.ActionPolicy{
			AllowedExecCommands: []string{"go"},
			AllowedExecRoots:    []string{root},
			MaxExecTimeoutMS:    2000,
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

func TestExecReturnsErrorForNonZeroExit(t *testing.T) {
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	svc := newTestService(t, config.Config{
		AllowExecActions: true,
		ActionPolicy: config.ActionPolicy{
			AllowedExecCommands: []string{exe},
			AllowedExecRoots:    []string{root},
			MaxExecTimeoutMS:    1000,
		},
	})

	result, err := svc.Exec(ExecRequest{
		Command: exe,
		Args:    []string{"-test.run=TestExecHelperProcess", "--"},
		Cwd:     root,
		Env: map[string]string{
			"SLATE_TEST_HELPER":      "1",
			"SLATE_TEST_HELPER_MODE": "exit",
			"SLATE_TEST_HELPER_CODE": "3",
		},
	})
	var execErr *ExecError
	if !errors.As(err, &execErr) {
		t.Fatalf("expected ExecError, got %v", err)
	}
	if result.ExitCode != 3 {
		t.Fatalf("expected exit code 3, got %d", result.ExitCode)
	}
	if execErr.Result.ExitCode != 3 {
		t.Fatalf("expected error result exit code 3, got %d", execErr.Result.ExitCode)
	}
}

func TestExecReturnsErrorOnTimeout(t *testing.T) {
	root := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	svc := newTestService(t, config.Config{
		AllowExecActions: true,
		ActionPolicy: config.ActionPolicy{
			AllowedExecCommands: []string{exe},
			AllowedExecRoots:    []string{root},
			MaxExecTimeoutMS:    50,
		},
	})

	result, err := svc.Exec(ExecRequest{
		Command:   exe,
		Args:      []string{"-test.run=TestExecHelperProcess", "--"},
		Cwd:       root,
		TimeoutMS: 5000,
		Env: map[string]string{
			"SLATE_TEST_HELPER":      "1",
			"SLATE_TEST_HELPER_MODE": "sleep",
			"SLATE_TEST_HELPER_MS":   "250",
		},
	})
	var execErr *ExecError
	if !errors.As(err, &execErr) {
		t.Fatalf("expected ExecError, got %v", err)
	}
	if !result.TimedOut {
		t.Fatalf("expected timeout result, got %+v", result)
	}
}

func TestExecReturnsEffectiveCwdWhenOmitted(t *testing.T) {
	svc := newTestService(t, config.Config{AllowExecActions: true})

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

func TestExecDisabledByDefault(t *testing.T) {
	svc := newTestService(t, config.Config{})

	if _, err := svc.Exec(ExecRequest{Command: "go", Args: []string{"env", "GOOS"}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("expected denied exec when allow_exec_actions=false, got %v", err)
	}
}

func TestReadJSONRejectsUnknownFields(t *testing.T) {
	var req ExecRequest
	err := ReadJSON(strings.NewReader(`{"command":"go","bogus":true}`), &req)
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected invalid request error, got %v", err)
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

func copyCurrentExecutable(t *testing.T, name string) string {
	t.Helper()

	src, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read executable: %v", err)
	}
	dst := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(dst, data, 0755); err != nil {
		t.Fatalf("write executable copy: %v", err)
	}
	return dst
}

func TestExecHelperProcess(t *testing.T) {
	if os.Getenv("SLATE_TEST_HELPER") != "1" {
		return
	}

	switch os.Getenv("SLATE_TEST_HELPER_MODE") {
	case "sleep":
		ms := 250 * time.Millisecond
		if raw := os.Getenv("SLATE_TEST_HELPER_MS"); raw != "" {
			if parsed, err := time.ParseDuration(raw + "ms"); err == nil {
				ms = parsed
			}
		}
		time.Sleep(ms)
		fmt.Fprintln(os.Stdout, "slept")
		os.Exit(0)
	case "exit":
		code := 1
		if raw := os.Getenv("SLATE_TEST_HELPER_CODE"); raw != "" {
			fmt.Sscanf(raw, "%d", &code)
		}
		fmt.Fprintln(os.Stderr, "helper exit")
		os.Exit(code)
	default:
		os.Exit(0)
	}
}
