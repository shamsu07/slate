package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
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
	statJSON = false
	bootstrapProgressPath = "/mem/session/subagents/progress.md"
	bootstrapContextPaths = nil
	bootstrapTask = ""
	statusJSON = false
	daemonPort = 0
	historyLimit = 20
	historyJSON = false
	diffFrom = ""
	diffTo = ""
	diffJSON = false
	httpMethod = http.MethodGet
	httpHeaders = nil
	httpBody = ""
	httpBodyFromStdin = false
	httpTimeoutMS = 0
	httpJSON = false
	authJSON = false
	authEnvVar = ""
	authHeader = "Authorization"
	authPrefix = ""
	mountFilePath = ""
	mountJSON = false
	mountReplace = false
	watchTimeoutMS = 30000
	watchSince = ""
	watchJSON = false
	subagentStatusJSON = false
	subagentListJSON = false
	subagentListRoot = "/mem/session"
	subagentResultJSON = false
	subagentResultFrom = ""
	restoreCommit = ""
	restoreHead = ""
	cfgSlateDir = ""
	cfgWorkspace = "base"
	lookupSlateOnPath = execLookPath
	currentSlateExecutable = osExecutable
	currentSlateArg0 = processArg0
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetIn(strings.NewReader(input))
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return buf.String(), err
}

func enableHTTPActions(t *testing.T, dir string) {
	t.Helper()

	cfg, err := config.Load(dir)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	cfg.AllowHTTPActions = true
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
}

func writeMountManifest(t *testing.T, dir string, manifest map[string]any) string {
	t.Helper()

	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	path := filepath.Join(dir, "mount.json")
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	return path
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
	if !strings.Contains(out, "auto-initialize local storage") {
		t.Fatalf("expected direct CLI hint, got: %s", out)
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

func TestCLICommandsAutoInitializeStorage(t *testing.T) {
	dir := t.TempDir()

	lsOut := executeCmd(t, "ls", "--slate-dir", dir, "/mem")
	if !strings.Contains(lsOut, "CLAUDE.md") {
		t.Fatalf("expected seeded CLAUDE.md after auto-init, got: %s", lsOut)
	}

	executeCmd(t, "write", "--slate-dir", dir, "/mem/notes.md", "hello")

	if got := executeCmd(t, "read", "--slate-dir", dir, "/mem/notes.md"); got != "hello" {
		t.Fatalf("unexpected read output after auto-init: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "slate.db")); err != nil {
		t.Fatalf("expected auto-init db, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "config.json")); err != nil {
		t.Fatalf("expected auto-init config, got: %v", err)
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

func TestCLIHTTPDisabledByDefault(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	out, err := executeCmdErr(t, "http", "--slate-dir", dir, "https://example.com")
	if err == nil {
		t.Fatal("expected http command to fail when allow_http_actions is disabled")
	}
	if !strings.Contains(out, "HTTP actions are disabled") {
		t.Fatalf("expected disabled error, got: %s", out)
	}
}

func TestCLIHTTPJSONAndAuditLog(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	enableHTTPActions(t, dir)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		_ = r.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"method":       r.Method,
			"content_type": r.Header.Get("Content-Type"),
			"body":         string(body),
		})
	}))
	defer server.Close()

	out := executeCmdWithInput(t, `{"hello":"world"}`,
		"http",
		"--slate-dir", dir,
		"--stdin",
		"-H", "Content-Type: application/json",
		"--json",
		server.URL,
	)

	var result map[string]any
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatalf("decode http json: %v", err)
	}
	if result["status_code"] != float64(http.StatusOK) {
		t.Fatalf("expected status_code=200, got %v", result["status_code"])
	}
	if result["method"] != http.MethodPost {
		t.Fatalf("expected auto POST, got %v", result["method"])
	}
	body := result["body"].(string)
	if !strings.Contains(body, `"method":"POST"`) {
		t.Fatalf("expected echoed POST body, got %s", body)
	}
	if !strings.Contains(body, `"content_type":"application/json"`) {
		t.Fatalf("expected echoed content type, got %s", body)
	}

	engine, err := state.Open(filepath.Join(dir, "slate.db"))
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	defer engine.Close()

	logs, err := engine.ListActionLogs("base", 10)
	if err != nil {
		t.Fatalf("list action logs: %v", err)
	}
	if len(logs) == 0 {
		t.Fatal("expected at least one action log entry")
	}
	if logs[0].ActionType != "http" {
		t.Fatalf("expected latest action log to be http, got %s", logs[0].ActionType)
	}
	if logs[0].Target != server.URL {
		t.Fatalf("expected logged target %q, got %q", server.URL, logs[0].Target)
	}
}

func TestCLIAuthMountReadInspectAndRefresh(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	enableHTTPActions(t, dir)

	t.Setenv("SLATE_TEST_MOUNT_TOKEN", "secret-token")
	executeCmd(t,
		"auth", "add-header-env",
		"--slate-dir", dir,
		"--env", "SLATE_TEST_MOUNT_TOKEN",
		"--header", "Authorization",
		"--prefix", "Bearer",
		"demo-auth",
	)

	issueBody := "Initial body"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer secret-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/issues":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"number": 123, "title": "First issue", "state": "open"},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/widget/issues/123":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number": 123,
				"title":  "First issue",
				"state":  "open",
				"body":   issueBody,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manifestPath := writeMountManifest(t, dir, map[string]any{
		"version":      1,
		"name":         "demo",
		"kind":         "rest",
		"base_url":     server.URL,
		"auth_profile": "demo-auth",
		"collections": []map[string]any{
			{
				"path":          "repos/{owner}/{repo}/issues",
				"remote_path":   "/repos/{owner}/{repo}/issues",
				"item_id_field": "number",
				"title_field":   "title",
				"summary_fields": []string{
					"state",
				},
			},
		},
		"resources": []map[string]any{
			{
				"path":        "repos/{owner}/{repo}/issues/{number}",
				"remote_path": "/repos/{owner}/{repo}/issues/{number}",
				"title_field": "title",
				"body_field":  "body",
				"summary_fields": []string{
					"state",
				},
			},
		},
	})

	executeCmd(t, "mount", "add", "--slate-dir", dir, "-f", manifestPath)

	if out := executeCmd(t, "mount", "list", "--slate-dir", dir); !strings.Contains(out, "demo") {
		t.Fatalf("expected mount list to include demo, got: %s", out)
	}
	if out := executeCmd(t, "auth", "inspect", "--slate-dir", dir, "demo-auth"); !strings.Contains(out, "ready: true") {
		t.Fatalf("expected auth inspect readiness, got: %s", out)
	}
	if out := executeCmd(t, "ls", "--slate-dir", dir, "/mnt"); !strings.Contains(out, "demo/") {
		t.Fatalf("expected /mnt to include demo, got: %s", out)
	}

	collectionList := executeCmd(t, "ls", "--slate-dir", dir, "/mnt/demo/repos/acme/widget/issues")
	if !strings.Contains(collectionList, "123/") || !strings.Contains(collectionList, "data.json") {
		t.Fatalf("expected mounted collection entries, got: %s", collectionList)
	}

	resourceJSON := executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/repos/acme/widget/issues/123/data.json")
	if !strings.Contains(resourceJSON, `"body": "Initial body"`) {
		t.Fatalf("expected full resource body, got: %s", resourceJSON)
	}

	healthJSON := executeCmd(t, "read", "--slate-dir", dir, "/sys/mounts/demo/health.json")
	if !strings.Contains(healthJSON, `"auth_ready": true`) {
		t.Fatalf("expected auth_ready in health, got: %s", healthJSON)
	}

	issueBody = "Updated body"
	executeCmd(t, "mount", "refresh", "--slate-dir", dir, "demo", "repos/acme/widget/issues/123")
	resourceJSON = executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/repos/acme/widget/issues/123/data.json")
	if !strings.Contains(resourceJSON, `"body": "Updated body"`) {
		t.Fatalf("expected refreshed resource body, got: %s", resourceJSON)
	}
}

func TestCLIMountedActionJob(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	enableHTTPActions(t, dir)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/repos/acme/widget/issues" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		_ = r.Body.Close()
		if r.Header.Get("Idempotency-Key") != "job-1" {
			t.Fatalf("expected Idempotency-Key header, got %q", r.Header.Get("Idempotency-Key"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"received": string(body),
			"status":   "created",
		})
	}))
	defer server.Close()

	manifestPath := writeMountManifest(t, dir, map[string]any{
		"version":  1,
		"name":     "demo",
		"kind":     "rest",
		"base_url": server.URL,
		"actions": []map[string]any{
			{
				"name":        "create",
				"target_dir":  "repos/{owner}/{repo}/issues",
				"method":      "POST",
				"remote_path": "/repos/{owner}/{repo}/issues",
			},
		},
	})
	executeCmd(t, "mount", "add", "--slate-dir", dir, "-f", manifestPath)

	executeCmd(t,
		"write",
		"--slate-dir", dir,
		"/mnt/demo/repos/acme/widget/issues/.actions/create/jobs/job-1/input.json",
		`{"title":"Ship it","body":"Now","_slate":{"idempotency_key":"job-1"}}`,
	)

	statusJSON := executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/repos/acme/widget/issues/.actions/create/jobs/job-1/status.json")
	if !strings.Contains(statusJSON, `"state": "succeeded"`) {
		t.Fatalf("expected successful job status, got: %s", statusJSON)
	}

	resultJSON := executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/repos/acme/widget/issues/.actions/create/jobs/job-1/result.json")
	if !strings.Contains(resultJSON, `"status_code": 201`) {
		t.Fatalf("expected 201 result, got: %s", resultJSON)
	}
	var resultPayload map[string]any
	if err := json.Unmarshal([]byte(resultJSON), &resultPayload); err != nil {
		t.Fatalf("decode job result: %v", err)
	}
	body, _ := resultPayload["body"].(string)
	if !strings.Contains(body, `"status":"created"`) {
		t.Fatalf("expected remote response body in result, got: %s", resultJSON)
	}
}

func TestCLIMountedReadRequiresHTTPActions(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	manifestPath := writeMountManifest(t, dir, map[string]any{
		"version":  1,
		"name":     "demo",
		"kind":     "rest",
		"base_url": "https://api.example.com",
		"resources": []map[string]any{
			{
				"path":        "items/{id}",
				"remote_path": "/items/{id}",
			},
		},
	})
	executeCmd(t, "mount", "add", "--slate-dir", dir, "-f", manifestPath)

	if _, err := executeCmdErr(t, "read", "--slate-dir", dir, "/mnt/demo/items/123/data.json"); err == nil || !strings.Contains(err.Error(), "HTTP actions are disabled") {
		t.Fatalf("expected mounted read to enforce HTTP policy, got: %v", err)
	}
}

func TestCLIInvalidMountManifestDoesNotBreakMem(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	if err := os.MkdirAll(filepath.Join(dir, "mounts"), 0700); err != nil {
		t.Fatalf("mkdir mounts: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mounts", "bad.json"), []byte(`{"version":1,"name":"bad","kind":"rest","base_url":"http://example.com","resources":[{"path":"oops"}]}`), 0600); err != nil {
		t.Fatalf("write invalid manifest: %v", err)
	}

	executeCmd(t, "write", "--slate-dir", dir, "/mem/notes.md", "still works")
	if got := executeCmd(t, "read", "--slate-dir", dir, "/mem/notes.md"); got != "still works" {
		t.Fatalf("expected /mem read to survive invalid mount manifest, got: %q", got)
	}
	if out := executeCmd(t, "ls", "--slate-dir", dir, "/mnt"); strings.TrimSpace(out) != "" {
		t.Fatalf("expected invalid mounts to be ignored by /mnt listing, got: %q", out)
	}
}

func TestCLIMountedActionJobFailureReturnsError(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	enableHTTPActions(t, dir)

	manifestPath := writeMountManifest(t, dir, map[string]any{
		"version":  1,
		"name":     "demo",
		"kind":     "rest",
		"base_url": "http://127.0.0.1:1",
		"actions": []map[string]any{
			{
				"name":        "create",
				"target_dir":  "items",
				"method":      "POST",
				"remote_path": "/items",
			},
		},
	})
	executeCmd(t, "mount", "add", "--slate-dir", dir, "-f", manifestPath)

	if _, err := executeCmdErr(t, "write", "--slate-dir", dir, "/mnt/demo/items/.actions/create/jobs/job-1/input.json", `{"name":"x"}`); err == nil {
		t.Fatal("expected mounted action failure to return a CLI error")
	}

	statusJSON := executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/items/.actions/create/jobs/job-1/status.json")
	if !strings.Contains(statusJSON, `"state": "failed"`) {
		t.Fatalf("expected failed job status, got: %s", statusJSON)
	}
}

func TestCLIMountReplaceClearsStaleCache(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	enableHTTPActions(t, dir)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old/123":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "123", "value": "old"})
		case "/new/123":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "123", "value": "new"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	manifestPath := writeMountManifest(t, dir, map[string]any{
		"version":  1,
		"name":     "demo",
		"kind":     "rest",
		"base_url": server.URL,
		"resources": []map[string]any{
			{
				"path":        "old/{id}",
				"remote_path": "/old/{id}",
			},
		},
	})
	executeCmd(t, "mount", "add", "--slate-dir", dir, "-f", manifestPath)
	executeCmd(t, "read", "--slate-dir", dir, "/mnt/demo/old/123/data.json")

	manifestPath = writeMountManifest(t, dir, map[string]any{
		"version":  1,
		"name":     "demo",
		"kind":     "rest",
		"base_url": server.URL,
		"resources": []map[string]any{
			{
				"path":        "new/{id}",
				"remote_path": "/new/{id}",
			},
		},
	})
	executeCmd(t, "mount", "add", "--slate-dir", dir, "--replace", "-f", manifestPath)

	out := executeCmd(t, "ls", "--slate-dir", dir, "/mnt/demo")
	if strings.Contains(out, "old/") || !strings.Contains(out, "new/") {
		t.Fatalf("expected replaced mount to expose only new state, got: %q", out)
	}
	if _, err := executeCmdErr(t, "read", "--slate-dir", dir, "/mnt/demo/old/123/data.json"); err == nil {
		t.Fatal("expected stale cached path to be removed after mount replacement")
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
	if payload["direct_cli_available"] != true {
		t.Fatalf("expected direct_cli_available=true, got: %v", payload["direct_cli_available"])
	}
	if !strings.Contains(payload["direct_cli_note"].(string), "/mem/...") {
		t.Fatalf("expected direct_cli_note with /mem guidance, got: %v", payload["direct_cli_note"])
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

func TestStatusJSONDirectCLIUnavailableWhenDatabaseIsBroken(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "slate.db"), []byte("not a sqlite database"), 0600); err != nil {
		t.Fatalf("write broken db: %v", err)
	}

	out := executeCmd(t, "status", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if payload["direct_cli_available"] != false {
		t.Fatalf("expected direct_cli_available=false, got: %v", payload["direct_cli_available"])
	}
	note, _ := payload["direct_cli_note"].(string)
	if !strings.Contains(note, "opening database") {
		t.Fatalf("expected failure reason in direct_cli_note, got: %q", note)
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

func TestStatusJSONKeepsLiveRuntimeFilesWhenPIDFileIsEmpty(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_api/v1/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), nil, 0600); err != nil {
		t.Fatalf("write empty pid: %v", err)
	}
	statusJSON := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"url":"` + server.URL + `","mount_status":"disabled","mount_required":false}`
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(statusJSON), 0600); err != nil {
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
	if _, err := os.Stat(filepath.Join(dir, "slate.pid")); err != nil {
		t.Fatalf("expected live pid file to remain, got: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "status.json")); err != nil {
		t.Fatalf("expected live status file to remain, got: %v", err)
	}
}

func TestSlateCommandUsesCurrentExecutableWhenInvokedAsSlate(t *testing.T) {
	lookupSlateOnPath = func(string) (string, error) {
		return "", os.ErrNotExist
	}
	currentSlateArg0 = func() string { return "./bin/slate" }
	currentSlateExecutable = func() (string, error) {
		return "/tmp/slate/bin/slate", nil
	}

	got := slateCommand("/tmp/slate-data", "agent-a")
	want := `"/tmp/slate/bin/slate" --slate-dir "/tmp/slate-data" --workspace agent-a`
	if got != want {
		t.Fatalf("unexpected slate command: got %q want %q", got, want)
	}
}

func TestDoctorCLICommandCheckWarnsWhenSlateMissing(t *testing.T) {
	lookupSlateOnPath = func(string) (string, error) {
		return "", os.ErrNotExist
	}
	currentSlateArg0 = func() string { return "./bin/slate" }
	currentSlateExecutable = func() (string, error) {
		return "/tmp/slate/bin/slate", nil
	}

	check := doctorCLICommandCheck()
	if check.level != "WARN" {
		t.Fatalf("expected WARN level, got %q", check.level)
	}
	if !strings.Contains(check.detail, "/tmp/slate/bin/slate") {
		t.Fatalf("expected direct executable hint, got %q", check.detail)
	}
}

func TestDoctorNotRunning(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "doctor", "--slate-dir", dir)

	if !strings.Contains(out, "WARN daemon") || !strings.Contains(out, "not running") {
		t.Fatalf("expected daemon warning, got: %s", out)
	}
	if !strings.Contains(out, "OK   direct") || !strings.Contains(out, "/mem/...") {
		t.Fatalf("expected direct CLI check, got: %s", out)
	}
	if !strings.Contains(out, slateCommand(dir, "")+" ls /mem") {
		t.Fatalf("expected direct CLI auto-init hint, got: %s", out)
	}
	if !strings.Contains(out, "HTTP API or optional WebDAV mount") {
		t.Fatalf("expected daemon-optional guidance, got: %s", out)
	}
	if !strings.Contains(out, "will create them on first use") {
		t.Fatalf("expected storage auto-init guidance, got: %s", out)
	}
}

func TestDoctorReachableMounted(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/_api/v1/health" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{}`), 0600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "slate.db"), []byte("db"), 0600); err != nil {
		t.Fatalf("write db: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "slate.pid"), []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
		t.Fatalf("write pid: %v", err)
	}
	statusJSON := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"url":"` + server.URL + `","mount_point":"/tmp/slate","mount_status":"mounted","mount_required":false}`
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(statusJSON), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "doctor", "--slate-dir", dir)
	if !strings.Contains(out, "OK   daemon") {
		t.Fatalf("expected daemon ok, got: %s", out)
	}
	if !strings.Contains(out, "OK   api") || !strings.Contains(out, server.URL) {
		t.Fatalf("expected api ok with live url, got: %s", out)
	}
	if !strings.Contains(out, "OK   mount") || !strings.Contains(out, "mounted at /tmp/slate") {
		t.Fatalf("expected mount ok, got: %s", out)
	}
}

func TestDoctorOptionalMountFailure(t *testing.T) {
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
	statusJSON := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"url":"` + server.URL + `","mount_point":"/tmp/slate","mount_status":"failed","mount_required":false,"mount_error":"gio mount: exit status 1"}`
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(statusJSON), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "doctor", "--slate-dir", dir)
	if !strings.Contains(out, "WARN mount") || !strings.Contains(out, "mount failed but is optional") {
		t.Fatalf("expected optional mount warning, got: %s", out)
	}
	if !strings.Contains(out, "Mount failure is non-fatal; continue with direct CLI or API access") {
		t.Fatalf("expected fallback guidance, got: %s", out)
	}
}

func TestDoctorDirectCLIUnavailable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "slate.db"), []byte("not a sqlite database"), 0600); err != nil {
		t.Fatalf("write broken db: %v", err)
	}

	out := executeCmd(t, "doctor", "--slate-dir", dir)
	if !strings.Contains(out, "FAIL direct") {
		t.Fatalf("expected direct CLI failure, got: %s", out)
	}
	if !strings.Contains(out, "opening database") {
		t.Fatalf("expected direct CLI failure detail, got: %s", out)
	}
}

func TestDoctorExternalMountDoesNotClaimConfiguredPath(t *testing.T) {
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
	statusJSON := `{"pid":` + strconv.Itoa(os.Getpid()) + `,"url":"` + server.URL + `","mount_status":"external","mount_required":false}`
	if err := os.WriteFile(filepath.Join(dir, "status.json"), []byte(statusJSON), 0600); err != nil {
		t.Fatalf("write status: %v", err)
	}

	out := executeCmd(t, "doctor", "--slate-dir", dir)
	if !strings.Contains(out, "INFO mount") || !strings.Contains(out, "did not verify a local mount path") {
		t.Fatalf("expected external mount info, got: %s", out)
	}
	if strings.Contains(out, "mounted at") {
		t.Fatalf("did not expect doctor to claim a mount point, got: %s", out)
	}
}

func TestBootstrapSubagent(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "bootstrap", "subagent", "--slate-dir", dir, "--progress", "/mem/session/workers/a.md", "--context", "/mem/session/plan.md", "--context", "/mem/session/notes.md")

	if !strings.Contains(out, slateCommand(dir, "")+" status --json") {
		t.Fatalf("expected status command in output, got: %s", out)
	}
	if !strings.Contains(out, "direct_cli_available=true") {
		t.Fatalf("expected direct cli guidance in output, got: %s", out)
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
	if !strings.Contains(out, "slate subagent list --json") {
		t.Fatalf("expected coordinator rediscovery hint, got: %s", out)
	}
	if !strings.Contains(out, "stat /mem/CLAUDE.md") {
		t.Fatalf("expected stat command in output, got: %s", out)
	}
	if !strings.Contains(out, "subagent result /mem/session/workers/a.md") {
		t.Fatalf("expected coordinator result helper, got: %s", out)
	}
	if strings.Contains(out, "/_api/v1/actions/exec") {
		t.Fatalf("did not expect API-first exec example, got: %s", out)
	}
}

func TestBootstrapSubagentUsesUnquotedWorkspaceFlag(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "bootstrap", "subagent", "--slate-dir", dir, "--workspace", "agent-a")

	if !strings.Contains(out, slateCommand(dir, "agent-a")+" status --json") {
		t.Fatalf("expected unquoted workspace flag in output, got: %s", out)
	}
	if strings.Contains(out, `--workspace "agent-a"`) {
		t.Fatalf("did not expect quoted workspace flag, got: %s", out)
	}
}

func TestBootstrapSubagentEmbedsTask(t *testing.T) {
	dir := t.TempDir()
	out := executeCmd(t, "bootstrap", "subagent", "--slate-dir", dir, "--task", "implement retrykit core")

	if !strings.Contains(out, "task: implement retrykit core") {
		t.Fatalf("expected task in bootstrap output, got: %s", out)
	}
	if !strings.Contains(out, "summary: working on implement retrykit core") {
		t.Fatalf("expected task-specific summary, got: %s", out)
	}
}

func TestBootstrapSubagentUsesLiveDaemonURL(t *testing.T) {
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

	out := executeCmd(t, "bootstrap", "subagent", "--slate-dir", dir)
	if !strings.Contains(out, server.URL+"/_api/v1") {
		t.Fatalf("expected live daemon url in bootstrap output, got: %s", out)
	}
}

func TestRootHelpHighlightsDirectCLIAndWorkspaceSelection(t *testing.T) {
	out := executeCmd(t, "--help")

	if !strings.Contains(out, "auto-initialize local storage on first use") {
		t.Fatalf("expected auto-init help text, got: %s", out)
	}
	if !strings.Contains(out, "slate --workspace worker-1 ls /mem") {
		t.Fatalf("expected workspace example in help, got: %s", out)
	}
}

func TestSubagentHelpShowsStatusConvention(t *testing.T) {
	out := executeCmd(t, "subagent", "--help")

	if !strings.Contains(out, "status: pending|in_progress|blocked|complete") {
		t.Fatalf("expected shared status convention in help, got: %s", out)
	}
	if !strings.Contains(out, "/mem/session/subagents") || !strings.Contains(out, "/mem/session/workers") {
		t.Fatalf("expected canonical status roots in help, got: %s", out)
	}
	if !strings.Contains(out, "slate bootstrap subagent") {
		t.Fatalf("expected bootstrap reference in help, got: %s", out)
	}
}

func TestCLIWorkspaceIsolation(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/shared.md", "base")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-a", "/mem/shared.md", "agent-a")

	if got := executeCmd(t, "read", "--slate-dir", dir, "/mem/shared.md"); got != "base" {
		t.Fatalf("expected base workspace content, got %q", got)
	}
	if got := executeCmd(t, "read", "--slate-dir", dir, "--workspace", "agent-a", "/mem/shared.md"); got != "agent-a" {
		t.Fatalf("expected agent-a workspace content, got %q", got)
	}
	if got := executeCmd(t, "read", "--slate-dir", dir, "--workspace", "agent-b", "/mem/shared.md"); got != "base" {
		t.Fatalf("expected agent-b to inherit base content, got %q", got)
	}
}

func TestCLIWorkspaceFlagAcceptedBeforeSubcommand(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)

	executeCmd(t, "--slate-dir", dir, "--workspace", "agent-a", "write", "/mem/root-flag.md", "agent-a")

	if got := executeCmd(t, "--slate-dir", dir, "--workspace", "agent-a", "read", "/mem/root-flag.md"); got != "agent-a" {
		t.Fatalf("expected root-level workspace flag to select agent-a, got %q", got)
	}
	if _, err := executeCmdErr(t, "--slate-dir", dir, "read", "/mem/root-flag.md"); err == nil {
		t.Fatal("expected base workspace to stay unchanged")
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
	if _, ok := payload["path_state"]; !ok {
		t.Fatalf("expected path_state metadata, got %v", payload)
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

func TestCLIDiff(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/diff.md", "one\nsame\n")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/diff.md", "two\nsame\n")

	out := executeCmd(t, "diff", "--slate-dir", dir, "/mem/diff.md")
	if !strings.Contains(out, "--- /mem/diff.md (CURRENT~1)") {
		t.Fatalf("expected from header, got: %s", out)
	}
	if !strings.Contains(out, "-one") || !strings.Contains(out, "+two") {
		t.Fatalf("expected unified diff body, got: %s", out)
	}
}

func TestCLIStatJSONShowsShadowingNewerBase(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/shared.md", "base-v1")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "worker-a", "/mem/shared.md", "worker-a")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/shared.md", "base-v2")

	out := executeCmd(t, "stat", "--slate-dir", dir, "--workspace", "worker-a", "--json", "/mem/shared.md")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode stat json: %v", err)
	}
	pathState := payload["path_state"].(map[string]any)
	if pathState["shadowing_newer_base"] != true {
		t.Fatalf("expected shadowing_newer_base=true, got %v", pathState["shadowing_newer_base"])
	}
	effective := pathState["effective"].(map[string]any)["commit"].(map[string]any)
	if effective["SessionID"] != "worker-a" {
		t.Fatalf("expected worker-a effective commit, got %v", effective["SessionID"])
	}
	latestVisible := pathState["latest_visible"].(map[string]any)["commit"].(map[string]any)
	if latestVisible["SessionID"] != "base" {
		t.Fatalf("expected base latest visible commit, got %v", latestVisible["SessionID"])
	}
}

func TestCLISubagentResultAutoDiscoversWorkspace(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "worker-a", "/mem/session/subagents/worker-a.md", "status: complete\nresult_path: /mem/session/results/worker-a.md\n")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "worker-a", "/mem/session/results/worker-a.md", "worker result")

	out := executeCmd(t, "subagent", "result", "--slate-dir", dir, "/mem/session/subagents/worker-a.md")
	if out != "worker result" {
		t.Fatalf("unexpected result content: %q", out)
	}
}

func TestCLIWatchJSON(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/watch.md", "v1")

	go func() {
		time.Sleep(150 * time.Millisecond)
		engine, err := state.Open(filepath.Join(dir, "slate.db"))
		if err != nil {
			return
		}
		defer engine.Close()
		_, _ = engine.Write("base", "/mem/watch.md", []byte("v2"))
	}()

	out := executeCmd(t, "watch", "--slate-dir", dir, "--timeout-ms", "1000", "--json", "/mem/watch.md")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode watch json: %v", err)
	}
	if payload["timed_out"] != false {
		t.Fatalf("expected timed_out=false, got %v", payload["timed_out"])
	}
	snapshot := payload["snapshot"].(map[string]any)
	if snapshot["exists"] != true {
		t.Fatalf("expected existing snapshot, got %v", snapshot)
	}
	if snapshot["commit_id"] == "" {
		t.Fatalf("expected commit_id in watch snapshot, got %v", snapshot)
	}
}

func TestCLISubagentStatusJSON(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/worker-a.md", "status: complete\nsummary: finished\nresult_path: /mem/out.md\n")

	out := executeCmd(t, "subagent", "status", "--slate-dir", dir, "--json", "/mem/session/worker-a.md")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode subagent json: %v", err)
	}
	status := payload["status"].(map[string]any)
	if status["status"] != "complete" {
		t.Fatalf("expected complete status, got %v", status["status"])
	}
	if status["is_complete"] != true {
		t.Fatalf("expected is_complete=true, got %v", status["is_complete"])
	}
}

func TestCLISubagentListAcrossWorkspaces(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/subagents/base.md", "status: pending\ntask: base\n")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-a", "/mem/session/subagents/a.md", "status: in_progress\ntask: alpha\n")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-b", "/mem/session/workers/b.md", "status: complete\ntask: beta\n")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-b", "/mem/session/notes.md", "not a status file")

	out := executeCmd(t, "subagent", "list", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode subagent list json: %v", err)
	}
	entries := payload["entries"].([]any)
	if len(entries) != 3 {
		t.Fatalf("expected 3 status entries, got %d: %s", len(entries), out)
	}

	got := map[string]string{}
	for _, raw := range entries {
		entry := raw.(map[string]any)
		workspace := entry["workspace"].(string)
		path := entry["path"].(string)
		status := entry["status"].(map[string]any)
		got[workspace+"::"+path] = status["status"].(string)
	}

	if got["base::/mem/session/subagents/base.md"] != "pending" {
		t.Fatalf("missing base status entry: %v", got)
	}
	if got["agent-a::/mem/session/subagents/a.md"] != "in_progress" {
		t.Fatalf("missing agent-a status entry: %v", got)
	}
	if got["agent-b::/mem/session/workers/b.md"] != "complete" {
		t.Fatalf("missing agent-b status entry: %v", got)
	}
	if _, ok := got["agent-a::/mem/session/subagents/base.md"]; ok {
		t.Fatalf("did not expect inherited base status to be duplicated in agent-a: %v", got)
	}
}

func TestCLISubagentListIgnoresNonCanonicalSessionFilesByDefault(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/bootstrap.md", "status: pending|in_progress|blocked|complete\n")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/plan.md", "task: base\ndetail: investigate\n")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/subagents/a.md", "status: blocked\ntask: alpha\n")

	out := executeCmd(t, "subagent", "list", "--slate-dir", dir, "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode subagent list json: %v", err)
	}
	roots := payload["roots"].([]any)
	if len(roots) != 2 {
		t.Fatalf("expected 2 canonical roots, got %v", payload["roots"])
	}
	entries := payload["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 status entry, got %d: %s", len(entries), out)
	}
	entry := entries[0].(map[string]any)
	if entry["path"] != "/mem/session/subagents/a.md" {
		t.Fatalf("unexpected status entry path: %v", entry["path"])
	}
}

func TestCLISubagentListCustomRootRequiresKnownStatus(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/bootstrap.md", "status: pending|in_progress|blocked|complete\n")
	executeCmd(t, "write", "--slate-dir", dir, "/mem/session/worker.md", "status: blocked\ntask: beta\n")

	out := executeCmd(t, "subagent", "list", "--slate-dir", dir, "--root", "/mem", "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode custom-root subagent list json: %v", err)
	}
	entries := payload["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 explicit status entry, got %d: %s", len(entries), out)
	}
	entry := entries[0].(map[string]any)
	if entry["path"] != "/mem/session/worker.md" {
		t.Fatalf("unexpected custom-root status entry path: %v", entry["path"])
	}
}

func TestCLISubagentListHonorsWorkspaceFilter(t *testing.T) {
	dir := t.TempDir()
	executeCmd(t, "init", "--slate-dir", dir)
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-a", "/mem/session/subagents/a.md", "status: in_progress\ntask: alpha\n")
	executeCmd(t, "write", "--slate-dir", dir, "--workspace", "agent-b", "/mem/session/subagents/b.md", "status: blocked\ntask: beta\n")

	out := executeCmd(t, "subagent", "list", "--slate-dir", dir, "--workspace", "agent-a", "--json")
	var payload map[string]any
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("decode filtered subagent list json: %v", err)
	}
	entries := payload["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 filtered status entry, got %d: %s", len(entries), out)
	}
	entry := entries[0].(map[string]any)
	if entry["workspace"] != "agent-a" {
		t.Fatalf("expected agent-a workspace, got %v", entry["workspace"])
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
