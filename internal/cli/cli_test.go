package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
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
	searchLimit = 50
	searchJSON = false
	bootstrapProgressPath = "/mem/session/subagents/progress.md"
	bootstrapContextPaths = nil
	statusJSON = false
	daemonPort = 0
	historyLimit = 20
	historyJSON = false
	restoreCommit = ""
	restoreHead = ""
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

func TestCLIWriteAutoReadsPipedStdinWithoutFlag(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	executeCmdWithInput(t, "line 1\nline 2\n", "write", "--slate-dir", dir, "/mem/auto-stdin.md")

	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/auto-stdin.md")
	if readOut != "line 1\nline 2\n" {
		t.Fatalf("unexpected read output: %q", readOut)
	}
}

func TestCLISearch(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/search-a.md", "alpha\nneedle\nomega")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/search-b.md", "needle twice\nneedle again")

	out := executeCmd(t, "search", "--slate-dir", dir, "needle")
	if !strings.Contains(out, "/mem/search-a.md:2:needle") {
		t.Fatalf("expected first search result, got: %s", out)
	}
	if !strings.Contains(out, "/mem/search-b.md:1:needle twice") {
		t.Fatalf("expected second search result, got: %s", out)
	}
}

func TestCLISearchJSON(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/search-json.md", "needle here")

	out := executeCmd(t, "search", "--slate-dir", dir, "--json", "needle")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode search json: %v", err)
	}
	if payload["query"] != "needle" {
		t.Fatalf("unexpected query: %v", payload["query"])
	}
	matches := payload["matches"].([]any)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	first := matches[0].(map[string]any)
	if first["path"] != "/mem/search-json.md" {
		t.Fatalf("unexpected match path: %v", first["path"])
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
	if payload["reachable"] != false {
		t.Fatalf("expected reachable=false, got: %v", payload["reachable"])
	}
	if payload["mount_required"] != false {
		t.Fatalf("expected mount_required=false, got: %v", payload["mount_required"])
	}
}

func TestStatusJSONReachable(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_api/v1/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatalf("write pid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"url":"`+server.URL+`"}`), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "status", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if payload["running"] != true {
		t.Fatalf("expected running=true, got: %v", payload["running"])
	}
	if payload["reachable"] != true {
		t.Fatalf("expected reachable=true, got: %v", payload["reachable"])
	}
	if payload["health_state"] != "ok" {
		t.Fatalf("expected health_state=ok, got: %v", payload["health_state"])
	}
	if payload["health_path"] != server.URL+"/_api/v1/health" {
		t.Fatalf("unexpected health_path: %v", payload["health_path"])
	}
	if payload["mount_required"] != false {
		t.Fatalf("expected mount_required=false, got: %v", payload["mount_required"])
	}
}

func TestStatusJSONUnreachable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatalf("write pid: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(`{"pid":`+strconv.Itoa(os.Getpid())+`,"url":"http://127.0.0.1:1"}`), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "status", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if payload["running"] != true {
		t.Fatalf("expected running=true, got: %v", payload["running"])
	}
	if payload["reachable"] != false {
		t.Fatalf("expected reachable=false, got: %v", payload["reachable"])
	}
	if payload["health_error"] == "" {
		t.Fatalf("expected health_error, got: %v", payload)
	}
	if payload["mount_required"] != false {
		t.Fatalf("expected mount_required=false, got: %v", payload["mount_required"])
	}
}

func TestBootstrapSubagent(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "bootstrap", "subagent", "--slate-dir", dir, "--progress", "/mem/session/workers/a.md", "--context", "/mem/session/plan.md", "--context", "/mem/session/notes.md")

	if !strings.Contains(out, `slate --slate-dir "`+dir+`" status --json`) {
		t.Fatalf("expected status command in output, got: %s", out)
	}
	if !strings.Contains(out, "/mem/session/workers/a.md") {
		t.Fatalf("expected progress path in output, got: %s", out)
	}
	if !strings.Contains(out, "/mem/session/plan.md") || !strings.Contains(out, "/mem/session/notes.md") {
		t.Fatalf("expected context paths in output, got: %s", out)
	}
	if strings.Contains(out, "read /mem/CLAUDE.md") {
		t.Fatalf("did not expect hardcoded CLAUDE.md read in bootstrap output, got: %s", out)
	}
	if !strings.Contains(out, "status: pending|in_progress|blocked|complete") {
		t.Fatalf("expected shared status convention, got: %s", out)
	}
	if !strings.Contains(out, "/_api/v1/actions/exec") {
		t.Fatalf("expected exec action example, got: %s", out)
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

func TestCLIRestoreByHeadZero(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore-head-zero.md", "v1")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/restore-head-zero.md", "v2")

	out := executeCmd(t, "restore", "--slate-dir", dir, "--head", "0", "/mem/restore-head-zero.md")
	if !strings.Contains(out, "Restored /mem/restore-head-zero.md") {
		t.Fatalf("unexpected restore output: %s", out)
	}

	readOut := executeCmd(t, "read", "--slate-dir", dir, "/mem/restore-head-zero.md")
	if readOut != "v2" {
		t.Fatalf("expected restored content v2, got %q", readOut)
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
