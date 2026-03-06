package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func executeCmd(t *testing.T, args ...string) string {
	t.Helper()
	return executeCmdWithInput(t, "", args...)
}

func executeCmdWithInput(t *testing.T, input string, args ...string) string {
	t.Helper()
	writeFromStdin = false
	statusJSON = false
	daemonPort = 0
	historyLimit = 20
	cfgSlateDir = ""
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(args)
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("execute %v: %v", args, err)
	}
	return buf.String()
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
	if !strings.Contains(out, `"running": false`) {
		t.Fatalf("expected json running=false, got: %s", out)
	}
	if !strings.Contains(out, dir) {
		t.Fatalf("expected slate dir in status output, got: %s", out)
	}
}
