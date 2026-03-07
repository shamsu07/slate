package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func executeCmd(t *testing.T, args ...string) string {
	t.Helper()
	out, err := executeCmdWithInputErr(t, "", args...)
	if err != nil {
		t.Fatalf("execute %v: %v", args, err)
	}
	return out
}

func executeCmdWithInput(t *testing.T, input string, args ...string) string {
	t.Helper()
	out, err := executeCmdWithInputErr(t, input, args...)
	if err != nil {
		t.Fatalf("execute %v: %v", args, err)
	}
	return out
}

func executeCmdErr(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return executeCmdWithInputErr(t, "", args...)
}

func executeCmdWithInputErr(t *testing.T, input string, args ...string) (string, error) {
	t.Helper()
	writeFromStdin = false
	statusJSON = false
	daemonPort = 0
	historyLimit = 20
	historyJSON = false
	restoreCommit = ""
	restoreHead = 0
	cfgSlateDir = ""
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return buf.String(), err
}

func TestInitCreatesDB(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "init", "--slate-dir", dir)

	if !strings.Contains(out, "Initialized slate at") {
		t.Fatalf("unexpected output: %s", out)
	}

	// DB file should exist
	if _, err := os.Stat(filepath.Join(dir, "slate.db")); err != nil {
		t.Fatalf("db not created: %v", err)
	}

	// Config file should exist
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatalf("config not created: %v", err)
	}
}

func TestStatusNotRunning(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "status", "--slate-dir", dir)

	if !strings.Contains(out, "not running") {
		t.Fatalf("expected 'not running', got: %s", out)
	}
}

func TestHistoryNoData(t *testing.T) {
	dir := t.TempDir()
	// Init first to create DB
	executeCmd(t, "init", "--slate-dir", dir)

	out := executeCmd(t, "history", "--slate-dir", dir, "/mem/nonexistent.md")
	if !strings.Contains(out, "No history") {
		t.Fatalf("expected 'No history', got: %s", out)
	}
}

func TestInitSeedsClaudeMD(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	// Verify CLAUDE.md was seeded by checking history
	out := executeCmd(t, "history", "--slate-dir", dir, "/mem/CLAUDE.md")
	if strings.Contains(out, "No history") {
		t.Fatalf("CLAUDE.md was not seeded")
	}
	if !strings.Contains(out, "write") {
		t.Fatalf("expected write op in history, got: %s", out)
	}
}

func TestCLIReadWriteAndList(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	executeCmd(t, "write", "--slate-dir", dir, "/mem/notes.md", "hello")

	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/notes.md")
	if readOut != "hello" {
		t.Fatalf("unexpected read output: %q", readOut)
	}

	lsOut := executeCmd(t, "ls", "--slate-dir", dir, "/mem")
	if !strings.Contains(lsOut, "CLAUDE.md") || !strings.Contains(lsOut, "notes.md") {
		t.Fatalf("unexpected ls output: %s", lsOut)
	}
}

func TestCLIWriteFromStdinAndRemove(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	executeCmdWithInput(t, "hello from stdin", "write", "--slate-dir", dir, "--stdin", "/mem/stdin.md")
	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/stdin.md")
	if readOut != "hello from stdin" {
		t.Fatalf("unexpected read output: %q", readOut)
	}

	executeCmd(t, "rm", "--slate-dir", dir, "/mem/stdin.md")
	out := executeCmd(t, "history", "--slate-dir", dir, "/mem/stdin.md")
	if !strings.Contains(out, "delete") {
		t.Fatalf("expected delete history entry, got: %s", out)
	}
}

func TestStatusJSONNotRunning(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "status", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if payload["running"] != false {
		t.Fatalf("expected running=false, got: %v", payload["running"])
	}
	if payload["slate_dir"] != dir {
		t.Fatalf("expected slate_dir=%q, got: %v", dir, payload["slate_dir"])
	}
	if payload["version"] == "" {
		t.Fatal("expected version in status output")
	}
	if payload["db_path"] == "" || payload["config_path"] == "" || payload["pid_path"] == "" {
		t.Fatalf("expected operator paths in status output, got: %v", payload)
	}
}

func TestHistoryJSONIncludesFullCommitID(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/history.json.md", "v1")

	out := executeCmd(t, "history", "--slate-dir", dir, "--json", "/mem/history.json.md")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode history json: %v", err)
	}
	commits := payload["commits"].([]any)
	if len(commits) == 0 {
		t.Fatal("expected at least one commit")
	}
	first := commits[0].(map[string]any)
	if len(first["ID"].(string)) < 32 {
		t.Fatalf("expected full commit id, got %q", first["ID"])
	}
}

func TestCLIRestoreByHead(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore.md", "v1")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore.md", "v2")

	out := executeCmd(t, "restore", "--slate-dir", dir, "--head", "1", "/mem/restore.md")
	if !strings.Contains(out, "Restored /mem/restore.md") {
		t.Fatalf("unexpected restore output: %s", out)
	}

	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/restore.md")
	if readOut != "v1" {
		t.Fatalf("expected restored content v1, got %q", readOut)
	}
}

func TestCLIRestoreByCommit(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore-commit.md", "v1")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore-commit.md", "v2")

	historyOut := executeCmd(t, "history", "--slate-dir", dir, "--json", "/mem/restore-commit.md")
	var payload map[string]any
	if err := json.Unmarshal([]byte(historyOut), &payload); err != nil {
		t.Fatalf("decode history json: %v", err)
	}
	commits := payload["commits"].([]any)
	if len(commits) < 2 {
		t.Fatalf("expected at least 2 commits, got %d", len(commits))
	}
	sourceCommit := commits[1].(map[string]any)["ID"].(string)

	out := executeCmd(t, "restore", "--slate-dir", dir, "--commit", sourceCommit, "/mem/restore-commit.md")
	if !strings.Contains(out, "Restored /mem/restore-commit.md") {
		t.Fatalf("unexpected restore output: %s", out)
	}

	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/restore-commit.md")
	if readOut != "v1" {
		t.Fatalf("expected restored content v1, got %q", readOut)
	}
}

func TestStatusCleansStaleRuntimeFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), []byte("999999"), 0600); err != nil {
		t.Fatalf("write pid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(`{"pid":999999,"url":"http://127.0.0.1:1"}`), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "status", "--slate-dir", dir, "--json")
	if !strings.Contains(out, `"running": false`) {
		t.Fatalf("expected json running=false, got: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "slate.pid")); !os.IsNotExist(err) {
		t.Fatalf("expected stale pid to be removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "status.json")); !os.IsNotExist(err) {
		t.Fatalf("expected stale status to be removed, got err=%v", err)
	}
}

func TestCLIHistoryInvalidProviderPathHintsMemPrefix(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	_, err := executeCmdErr(t, "history", "--slate-dir", dir, "/taskrunner/history.md")
	if err == nil {
		t.Fatal("expected invalid path error")
	}
	if !strings.Contains(err.Error(), "/mem/...") {
		t.Fatalf("expected /mem hint in error, got %v", err)
	}
}

func TestCLIRestoreInvalidProviderPathHintsMemPrefix(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	_, err := executeCmdErr(t, "restore", "--slate-dir", dir, "--head", "1", "/taskrunner/restore.md")
	if err == nil {
		t.Fatal("expected invalid path error")
	}
	if !strings.Contains(err.Error(), "/mem/...") {
		t.Fatalf("expected /mem hint in error, got %v", err)
	}
}

func TestStopCleansStaleRuntimeFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), []byte("999999"), 0600); err != nil {
		t.Fatalf("write pid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(`{"pid":999999,"url":"http://127.0.0.1:1"}`), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "stop", "--slate-dir", dir)
	if !strings.Contains(out, "stale PID file") {
		t.Fatalf("expected stale PID cleanup message, got: %s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "slate.pid")); !os.IsNotExist(err) {
		t.Fatalf("expected stale pid to be removed, got err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "status.json")); !os.IsNotExist(err) {
		t.Fatalf("expected stale status to be removed, got err=%v", err)
	}
}
