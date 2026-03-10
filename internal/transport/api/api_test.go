package api

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/shxms/slate/internal/action"
	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/internal/workspace"
	"github.com/shxms/slate/pkg/config"
)

func newTestHandler(t *testing.T) (*Handler, *state.Engine) {
	t.Helper()
	return newTestHandlerWithConfig(t, config.DefaultConfig())
}

func newTestHandlerWithConfig(t *testing.T, cfg config.Config) (*Handler, *state.Engine) {
	t.Helper()
	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	v, err := workspace.NewVFS(cfg, e, "base")
	if err != nil {
		t.Fatalf("create workspace: %v", err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewWithDependencies(v, e, cfg, nil, logger)
	return h, e
}

func doReq(t *testing.T, h *Handler, method, path string, body string) *httptest.ResponseRecorder {
	t.Helper()
	return doReqWithHeaders(t, h, method, path, body, nil)
}

func doReqWithHeaders(t *testing.T, h *Handler, method, path string, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var bodyReader io.Reader
	if body != "" {
		bodyReader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, bodyReader)
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func decodeJSON(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		t.Fatalf("decode JSON %q: %v", w.Body.String(), err)
	}
	return m
}

func TestAPIHealth(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AllowExecActions = true
	cfg.ActionPolicy = config.ActionPolicy{
		AllowedExecCommands: []string{"go"},
		MaxExecTimeoutMS:    1000,
	}
	h, _ := newTestHandlerWithConfig(t, cfg)
	w := doReq(t, h, "GET", "/_api/v1/health", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	m := decodeJSON(t, w)
	if m["status"] != "ok" {
		t.Fatalf("got status %v", m["status"])
	}
	actions := m["actions"].([]any)
	if len(actions) != 4 {
		t.Fatalf("expected 4 actions, got %d", len(actions))
	}
	if m["http_enabled"] != false {
		t.Fatalf("expected http_enabled false, got %v", m["http_enabled"])
	}
	if m["exec_enabled"] != true {
		t.Fatalf("expected exec_enabled true, got %v", m["exec_enabled"])
	}
	if m["history_depth_limit"].(float64) != float64(vfs.HistoryDepthLimit()) {
		t.Fatalf("unexpected history depth limit: %v", m["history_depth_limit"])
	}
	if m["schema_version"].(float64) != float64(state.SchemaVersion()) {
		t.Fatalf("unexpected schema version: %v", m["schema_version"])
	}
	if m["discovery_path"] != "/_api/v1" {
		t.Fatalf("unexpected discovery_path: %v", m["discovery_path"])
	}
	if m["mount_required"] != false {
		t.Fatalf("expected mount_required=false, got %v", m["mount_required"])
	}
	if m["mount_enabled"] != false {
		t.Fatalf("expected mount_enabled=false, got %v", m["mount_enabled"])
	}
	if m["workspace_root"] != "" {
		t.Fatalf("expected empty workspace_root when mount is disabled, got %v", m["workspace_root"])
	}
	if m["workspace"] != "base" {
		t.Fatalf("expected base workspace, got %v", m["workspace"])
	}
	if m["workspace_header"] != workspaceHeader {
		t.Fatalf("unexpected workspace_header: %v", m["workspace_header"])
	}
	if m["pid"].(float64) <= 0 {
		t.Fatalf("expected positive pid, got %v", m["pid"])
	}
	policy := m["action_policy"].(map[string]any)
	allowed := policy["allowed_exec_commands"].([]any)
	if len(allowed) != 1 || allowed[0] != "go" {
		t.Fatalf("unexpected action policy commands: %v", allowed)
	}
}

func TestAPIHealthIgnoresInvalidWorkspaceHeader(t *testing.T) {
	h, _ := newTestHandler(t)
	w := doReqWithHeaders(t, h, "GET", "/_api/v1/health", "", map[string]string{
		workspaceHeader: "!!!invalid!!!",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["workspace"] != state.BaseWorkspaceID {
		t.Fatalf("expected base workspace, got %v", m["workspace"])
	}
}

func TestAPIDiscovery(t *testing.T) {
	h, _ := newTestHandler(t)
	w := doReq(t, h, "GET", "/_api/v1", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "\n  \"") {
		t.Fatalf("expected pretty-printed discovery JSON, got %q", w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["api_prefix"] != "/_api/v1" {
		t.Fatalf("unexpected api_prefix: %v", m["api_prefix"])
	}
	if m["help_path"] != "/_api/v1/help" {
		t.Fatalf("unexpected help_path: %v", m["help_path"])
	}
	workspace := m["workspace"].(map[string]any)
	if workspace["header"] != workspaceHeader {
		t.Fatalf("unexpected workspace header contract: %v", workspace)
	}
	namespaces := m["namespaces"].(map[string]any)
	if namespaces["context"] != "/mem/..." {
		t.Fatalf("unexpected context namespace: %v", namespaces["context"])
	}
	if namespaces["mounts"] != "/mnt/<name>/..." {
		t.Fatalf("unexpected mounts namespace: %v", namespaces["mounts"])
	}
	if namespaces["system"] != "/sys/mounts/<name>/..." {
		t.Fatalf("unexpected system namespace: %v", namespaces["system"])
	}

	actionsRoot := m["actions"].(map[string]any)
	if actionsRoot["path"] != "/_api/v1/actions" {
		t.Fatalf("unexpected actions path: %v", actionsRoot["path"])
	}
	stats := m["stats"].(map[string]any)
	if stats["path"] != "/_api/v1/stats" {
		t.Fatalf("unexpected stats path: %v", stats["path"])
	}
	items := actionsRoot["items"].(map[string]any)
	execContract := items["exec"].(map[string]any)
	request := execContract["request"].(map[string]any)
	required := request["required"].([]any)
	if len(required) != 1 || required[0] != "command" {
		t.Fatalf("unexpected exec required fields: %v", required)
	}
	fields := request["fields"].(map[string]any)
	if _, ok := fields["env"]; !ok {
		t.Fatal("expected env field in exec request contract")
	}
	response := execContract["response"].(map[string]any)
	if _, ok := response["stderr"]; !ok {
		t.Fatal("expected stderr in exec response contract")
	}

	audit := m["audit"].(map[string]any)
	combined := audit["combined"].(map[string]any)
	if combined["path"] != "/_api/v1/audit" {
		t.Fatalf("unexpected combined audit path: %v", combined["path"])
	}
	actionsAudit := audit["actions"].(map[string]any)
	if actionsAudit["path"] != "/_api/v1/actions/logs" {
		t.Fatalf("unexpected actions audit path: %v", actionsAudit["path"])
	}
	files := m["files"].(map[string]any)
	search := files["search"].(map[string]any)
	if search["path"] != "/_api/v1/search/{path...}" {
		t.Fatalf("unexpected search path: %v", search["path"])
	}
	watch := files["watch"].(map[string]any)
	if watch["path"] != "/_api/v1/watch/{path...}" {
		t.Fatalf("unexpected watch path: %v", watch["path"])
	}
	diff := files["diff"].(map[string]any)
	if diff["path"] != "/_api/v1/diff/{path...}" {
		t.Fatalf("unexpected diff path: %v", diff["path"])
	}
	query := diff["query"].(map[string]any)
	if !strings.Contains(query["from"].(string), "CURRENT") {
		t.Fatalf("expected CURRENT revision docs, got %v", query["from"])
	}
	restore := files["restore"].(map[string]any)
	if restore["path"] != "/_api/v1/restore/{path...}" {
		t.Fatalf("unexpected restore path: %v", restore["path"])
	}
	subagentRoot := m["subagent"].(map[string]any)
	list := subagentRoot["list"].(map[string]any)
	if list["path"] != "/_api/v1/subagent/list" {
		t.Fatalf("unexpected subagent list path: %v", list["path"])
	}
	status := subagentRoot["status"].(map[string]any)
	if status["path"] != "/_api/v1/subagent/status/{path...}" {
		t.Fatalf("unexpected subagent status path: %v", status["path"])
	}
}

func TestAPIHelp(t *testing.T) {
	h, _ := newTestHandler(t)
	w := doReq(t, h, "GET", "/_api/v1/help", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); !strings.Contains(got, "text/plain") {
		t.Fatalf("unexpected content type: %s", got)
	}
	body := w.Body.String()
	if !strings.Contains(body, "Slate API Index") {
		t.Fatalf("missing title in help body: %q", body)
	}
	if !strings.Contains(body, "/mem/...") || !strings.Contains(body, "/mnt/<name>/...") || !strings.Contains(body, "/sys/mounts/<name>/...") || !strings.Contains(body, "~/slate/...") {
		t.Fatalf("missing path guidance in help body: %q", body)
	}
	if !strings.Contains(body, "/_api/v1/actions/exec") {
		t.Fatalf("missing actions in help body: %q", body)
	}
	if !strings.Contains(body, "/_api/v1/stats") {
		t.Fatalf("missing stats in help body: %q", body)
	}
	if !strings.Contains(body, "/_api/v1/search/{path...}?q=QUERY") {
		t.Fatalf("missing search in help body: %q", body)
	}
	if !strings.Contains(body, workspaceHeader) {
		t.Fatalf("missing workspace header guidance in help body: %q", body)
	}
	if !strings.Contains(body, "action-shaped equivalents") {
		t.Fatalf("missing action/files note in help body: %q", body)
	}
	if !strings.Contains(body, "/_api/v1/subagent/list?root=/mem/session") {
		t.Fatalf("missing subagent list in help body: %q", body)
	}
	if !strings.Contains(body, "all known workspaces") {
		t.Fatalf("missing subagent list scope note in help body: %q", body)
	}
}

func TestAPIActionDiscovery(t *testing.T) {
	h, _ := newTestHandler(t)
	w := doReq(t, h, "GET", "/_api/v1/actions", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), "\n  \"") {
		t.Fatalf("expected pretty-printed actions JSON, got %q", w.Body.String())
	}
	m := decodeJSON(t, w)
	actions := m["actions"].(map[string]any)
	if len(actions) != 4 {
		t.Fatalf("expected 4 actions, got %d", len(actions))
	}
	httpContract := actions["http"].(map[string]any)
	request := httpContract["request"].(map[string]any)
	optional := request["optional"].([]any)
	if len(optional) == 0 {
		t.Fatal("expected optional fields in http contract")
	}
}

func TestAPIStats(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/test.md", "hello")
	w := doReq(t, h, "GET", "/_api/v1/stats", "")
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	m := decodeJSON(t, w)
	if m["file_count"].(float64) < 1 {
		t.Fatalf("expected file_count >= 1, got %v", m["file_count"])
	}
	if m["commit_count"].(float64) < 1 {
		t.Fatalf("expected commit_count >= 1, got %v", m["commit_count"])
	}
	if _, ok := m["action_count"]; !ok {
		t.Fatal("expected action_count in stats")
	}
	if _, ok := m["db_size_bytes"]; !ok {
		t.Fatal("expected db_size_bytes in stats")
	}
	if _, ok := m["latest_commit_at"]; !ok {
		t.Fatal("expected latest_commit_at in stats")
	}
	latestCommit := m["latest_commit"].(map[string]any)
	if latestCommit["present"] != true {
		t.Fatalf("expected latest_commit.present=true, got %v", latestCommit["present"])
	}
	if latestCommit["path"] != "/mem/test.md" {
		t.Fatalf("unexpected latest_commit.path: %v", latestCommit["path"])
	}
	latestAction := m["latest_action"].(map[string]any)
	if latestAction["present"] != false {
		t.Fatalf("expected latest_action.present=false without actions, got %v", latestAction["present"])
	}
}

func TestAPIPutGetFile(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "PUT", "/_api/v1/files/mem/test.md", "hello world")
	if w.Code != 200 {
		t.Fatalf("PUT status %d: %s", w.Code, w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/test.md", "")
	if w.Code != 200 {
		t.Fatalf("GET status %d", w.Code)
	}
	if w.Body.String() != "hello world" {
		t.Fatalf("got %q, want %q", w.Body.String(), "hello world")
	}
}

func TestAPIWorkspaceIsolation(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base")
	if w.Code != http.StatusOK {
		t.Fatalf("base write status %d: %s", w.Code, w.Body.String())
	}
	w = doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/shared.md", "agent-a", map[string]string{
		workspaceHeader: "agent-a",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("workspace write status %d: %s", w.Code, w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/shared.md", "")
	if w.Body.String() != "base" {
		t.Fatalf("expected base content, got %q", w.Body.String())
	}
	w = doReqWithHeaders(t, h, "GET", "/_api/v1/files/mem/shared.md", "", map[string]string{
		workspaceHeader: "agent-a",
	})
	if w.Body.String() != "agent-a" {
		t.Fatalf("expected workspace content, got %q", w.Body.String())
	}
}

func TestAPIPutFileTooLarge(t *testing.T) {
	h, _ := newTestHandler(t)

	body := strings.Repeat("a", maxFileBodyBytes+1)
	w := doReq(t, h, "PUT", "/_api/v1/files/mem/large.md", body)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "body_too_large" {
		t.Fatalf("unexpected error code: %v", m["error"])
	}
}

func TestAPIDeleteFile(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/del.md", "data")

	w := doReq(t, h, "DELETE", "/_api/v1/files/mem/del.md", "")
	if w.Code != 200 {
		t.Fatalf("DELETE status %d", w.Code)
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/del.md", "")
	if w.Code != 404 {
		t.Fatalf("expected 404 after delete, got %d", w.Code)
	}
}

func TestAPIStat(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/info.md", "hello")

	w := doReq(t, h, "GET", "/_api/v1/stat/mem/info.md", "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["size"].(float64) != 5 {
		t.Fatalf("expected size 5, got %v", m["size"])
	}
	if m["commit_id"] == "" {
		t.Fatal("expected non-empty commit_id")
	}
}

func TestAPIList(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/a.md", "a")
	doReq(t, h, "PUT", "/_api/v1/files/mem/b.md", "b")

	w := doReq(t, h, "GET", "/_api/v1/ls/mem", "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	entries := m["entries"].([]any)
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 entries, got %d", len(entries))
	}
}

func TestAPISearch(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/search/a.md", "alpha\nneedle")
	doReq(t, h, "PUT", "/_api/v1/files/mem/search/b.md", "needle twice")

	w := doReq(t, h, "GET", "/_api/v1/search/mem/search?q=needle", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["path"] != "/mem/search" {
		t.Fatalf("unexpected path: %v", m["path"])
	}
	matches := m["matches"].([]any)
	if len(matches) != 2 {
		t.Fatalf("expected 2 matches, got %d", len(matches))
	}
	first := matches[0].(map[string]any)
	if first["path"] != "/mem/search/a.md" {
		t.Fatalf("unexpected first match: %v", first)
	}
}

func TestAPISearchRequiresQuery(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "GET", "/_api/v1/search/mem", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "missing_parameter" {
		t.Fatalf("expected missing_parameter, got %v", m["error"])
	}
	if m["parameter"] != "q" {
		t.Fatalf("expected parameter=q, got %v", m["parameter"])
	}
}

func TestAPIHistory(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/h.md", "v1")
	doReq(t, h, "PUT", "/_api/v1/files/mem/h.md", "v2")
	doReq(t, h, "PUT", "/_api/v1/files/mem/h.md", "v3")

	w := doReq(t, h, "GET", "/_api/v1/history/mem/h.md?limit=10", "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	commits := m["commits"].([]any)
	if len(commits) != 3 {
		t.Fatalf("expected 3 commits, got %d", len(commits))
	}
}

func TestAPIVersion(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/v.md", "v1")
	doReq(t, h, "PUT", "/_api/v1/files/mem/v.md", "v2")

	w := doReq(t, h, "GET", "/_api/v1/history/mem/v.md", "")
	m := decodeJSON(t, w)
	commits := m["commits"].([]any)
	firstCommit := commits[len(commits)-1].(map[string]any)["ID"].(string)

	w = doReq(t, h, "GET", "/_api/v1/version/mem/v.md?commit="+firstCommit, "")
	if w.Code != 200 {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "v1" {
		t.Fatalf("got %q, want %q", w.Body.String(), "v1")
	}
}

func TestAPIRestoreByHead(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/r.md", "v1")
	doReq(t, h, "PUT", "/_api/v1/files/mem/r.md", "v2")

	w := doReq(t, h, "POST", "/_api/v1/restore/mem/r.md", `{"head":1}`)
	if w.Code != http.StatusOK {
		t.Fatalf("restore status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["bytes"].(float64) != 2 {
		t.Fatalf("expected 2 bytes restored, got %v", m["bytes"])
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/r.md", "")
	if w.Code != http.StatusOK {
		t.Fatalf("get status %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "v1" {
		t.Fatalf("got %q, want %q", w.Body.String(), "v1")
	}
}

func TestAPIRestoreByHeadZero(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/r0.md", "v1")
	doReq(t, h, "PUT", "/_api/v1/files/mem/r0.md", "v2")

	w := doReq(t, h, "POST", "/_api/v1/restore/mem/r0.md", `{"head":0}`)
	if w.Code != http.StatusOK {
		t.Fatalf("restore status %d: %s", w.Code, w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/r0.md", "")
	if w.Code != http.StatusOK {
		t.Fatalf("get status %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "v2" {
		t.Fatalf("got %q, want %q", w.Body.String(), "v2")
	}
}

func TestAPIRestoreByCommit(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/r-commit.md", "v1")
	doReq(t, h, "PUT", "/_api/v1/files/mem/r-commit.md", "v2")

	w := doReq(t, h, "GET", "/_api/v1/history/mem/r-commit.md", "")
	if w.Code != http.StatusOK {
		t.Fatalf("history status %d: %s", w.Code, w.Body.String())
	}
	history := decodeJSON(t, w)
	commits := history["commits"].([]any)
	if len(commits) < 2 {
		t.Fatalf("expected at least 2 commits, got %d", len(commits))
	}
	sourceCommit := commits[1].(map[string]any)["ID"].(string)

	w = doReq(t, h, "POST", "/_api/v1/restore/mem/r-commit.md", `{"commit":"`+sourceCommit+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("restore-by-commit status %d: %s", w.Code, w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/files/mem/r-commit.md", "")
	if w.Code != http.StatusOK {
		t.Fatalf("get status %d: %s", w.Code, w.Body.String())
	}
	if w.Body.String() != "v1" {
		t.Fatalf("got %q, want %q", w.Body.String(), "v1")
	}
}

func TestAPIDiff(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/diff.md", "one\nsame\n")
	doReq(t, h, "PUT", "/_api/v1/files/mem/diff.md", "two\nsame\n")

	w := doReq(t, h, "GET", "/_api/v1/diff/mem/diff.md?from=HEAD~1&to=HEAD", "")
	if w.Code != http.StatusOK {
		t.Fatalf("diff status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	result := m["result"].(map[string]any)
	diff := result["diff"].(string)
	if !strings.Contains(diff, "-one") || !strings.Contains(diff, "+two") {
		t.Fatalf("expected diff body, got %s", diff)
	}
}

func TestAPIDiffDefaultsToCurrentLineage(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base-v1\n")
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/shared.md", "worker-v1\n", map[string]string{
		workspaceHeader: "worker-a",
	})
	doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base-v2\n")

	w := doReqWithHeaders(t, h, "GET", "/_api/v1/diff/mem/shared.md", "", map[string]string{
		workspaceHeader: "worker-a",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("diff status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	result := m["result"].(map[string]any)
	if result["path_state"] == nil {
		t.Fatalf("expected path_state metadata, got %v", result)
	}
	from := result["from"].(map[string]any)
	to := result["to"].(map[string]any)
	if from["ref"] != "CURRENT~1" || to["ref"] != "CURRENT" {
		t.Fatalf("unexpected default refs: from=%v to=%v", from["ref"], to["ref"])
	}
	diff := result["diff"].(string)
	if !strings.Contains(diff, "-base-v1") || !strings.Contains(diff, "+worker-v1") {
		t.Fatalf("unexpected diff body: %s", diff)
	}
}

func TestAPIDiffRejectsHiddenCommit(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base\n")
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/shared.md", "agent-a\n", map[string]string{
		workspaceHeader: "agent-a",
	})

	w := doReqWithHeaders(t, h, "GET", "/_api/v1/history/mem/shared.md", "", map[string]string{
		workspaceHeader: "agent-a",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("history status %d: %s", w.Code, w.Body.String())
	}
	history := decodeJSON(t, w)
	commits := history["commits"].([]any)
	if len(commits) < 1 {
		t.Fatalf("expected at least one commit, got %d", len(commits))
	}
	agentCommit := commits[0].(map[string]any)["ID"].(string)

	w = doReqWithHeaders(t, h, "GET", "/_api/v1/diff/mem/shared.md?from="+agentCommit+"&to=HEAD", "", map[string]string{
		workspaceHeader: "agent-b",
	})
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for hidden commit, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIWatch(t *testing.T) {
	h, e := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/watch.md", "v1")
	go func() {
		time.Sleep(150 * time.Millisecond)
		_, _ = e.Write("base", "/mem/watch.md", []byte("v2"))
	}()

	w := doReq(t, h, "GET", "/_api/v1/watch/mem/watch.md?timeout_ms=1000", "")
	if w.Code != http.StatusOK {
		t.Fatalf("watch status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["timed_out"] != false {
		t.Fatalf("expected timed_out=false, got %v", m["timed_out"])
	}
	snapshot := m["snapshot"].(map[string]any)
	if snapshot["commit_id"] == "" {
		t.Fatalf("expected commit_id in snapshot, got %v", snapshot)
	}
}

func TestAPIWatchRejectsUnknownSinceCommit(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/watch-invalid.md", "v1")

	w := doReq(t, h, "GET", "/_api/v1/watch/mem/watch-invalid.md?since_commit=missing-commit&timeout_ms=1000", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_path" {
		t.Fatalf("expected invalid_path, got %v", m["error"])
	}
}

func TestAPISubagentStatus(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/session/worker.md", "status: complete\nsummary: done\n")
	w := doReq(t, h, "GET", "/_api/v1/subagent/status/mem/session/worker.md", "")
	if w.Code != http.StatusOK {
		t.Fatalf("subagent status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	status := m["status"].(map[string]any)
	if status["status"] != "complete" {
		t.Fatalf("expected complete status, got %v", status["status"])
	}
	if status["is_complete"] != true {
		t.Fatalf("expected is_complete=true, got %v", status["is_complete"])
	}
}

func TestAPISubagentList(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/session/subagents/base.md", "status: pending\ntask: base\n")
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/session/subagents/a.md", "status: in_progress\ntask: alpha\n", map[string]string{
		workspaceHeader: "agent-a",
	})
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/session/workers/b.md", "status: complete\ntask: beta\n", map[string]string{
		workspaceHeader: "agent-b",
	})
	doReq(t, h, "PUT", "/_api/v1/files/mem/session/bootstrap.md", "status: pending|in_progress|blocked|complete\n")

	w := doReq(t, h, "GET", "/_api/v1/subagent/list", "")
	if w.Code != http.StatusOK {
		t.Fatalf("subagent list status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["workspace"] != state.BaseWorkspaceID {
		t.Fatalf("expected base workspace scope, got %v", m["workspace"])
	}
	entries := m["entries"].([]any)
	if len(entries) != 3 {
		t.Fatalf("expected 3 status entries, got %d: %s", len(entries), w.Body.String())
	}
	got := map[string]string{}
	for _, raw := range entries {
		entry := raw.(map[string]any)
		workspace := entry["workspace"].(string)
		path := entry["path"].(string)
		status := entry["status"].(map[string]any)["status"].(string)
		got[workspace+"::"+path] = status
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
}

func TestAPISubagentListRespectsWorkspaceHeader(t *testing.T) {
	h, _ := newTestHandler(t)

	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/session/subagents/a.md", "status: in_progress\ntask: alpha\n", map[string]string{
		workspaceHeader: "agent-a",
	})
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/session/subagents/b.md", "status: blocked\ntask: beta\n", map[string]string{
		workspaceHeader: "agent-b",
	})

	w := doReqWithHeaders(t, h, "GET", "/_api/v1/subagent/list", "", map[string]string{
		workspaceHeader: "agent-a",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("workspace subagent list status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["workspace"] != "agent-a" {
		t.Fatalf("expected agent-a workspace scope, got %v", m["workspace"])
	}
	entries := m["entries"].([]any)
	if len(entries) != 1 {
		t.Fatalf("expected 1 workspace-scoped entry, got %d: %s", len(entries), w.Body.String())
	}
	entry := entries[0].(map[string]any)
	if entry["workspace"] != "agent-a" {
		t.Fatalf("expected agent-a entry, got %v", entry["workspace"])
	}
}

func TestAPIFileGetSetsPathStateHeaders(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base-v1")
	doReqWithHeaders(t, h, "PUT", "/_api/v1/files/mem/shared.md", "worker-v1", map[string]string{
		workspaceHeader: "worker-a",
	})
	doReq(t, h, "PUT", "/_api/v1/files/mem/shared.md", "base-v2")

	w := doReqWithHeaders(t, h, "GET", "/_api/v1/files/mem/shared.md", "", map[string]string{
		workspaceHeader: "worker-a",
	})
	if w.Code != http.StatusOK {
		t.Fatalf("get status %d: %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Slate-Effective-Workspace") != "worker-a" {
		t.Fatalf("expected worker-a effective workspace header, got %q", w.Header().Get("X-Slate-Effective-Workspace"))
	}
	if w.Header().Get("X-Slate-Latest-Visible-Workspace") != state.BaseWorkspaceID {
		t.Fatalf("expected base latest visible workspace header, got %q", w.Header().Get("X-Slate-Latest-Visible-Workspace"))
	}
	if w.Header().Get("X-Slate-Shadowing-Newer-Base") != "true" {
		t.Fatalf("expected shadowing header, got %q", w.Header().Get("X-Slate-Shadowing-Newer-Base"))
	}
}

func TestAPIRestoreRequiresOneSelector(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "POST", "/_api/v1/restore/mem/r.md", `{}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_request" {
		t.Fatalf("expected invalid_request, got %v", m["error"])
	}
}

func TestAPIActionWriteRead(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "POST", "/_api/v1/actions/write", `{"path":"/mem/action.md","content":"hello from action"}`)
	if w.Code != 200 {
		t.Fatalf("write action status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["bytes"].(float64) != 17 {
		t.Fatalf("expected 17 bytes, got %v", m["bytes"])
	}

	w = doReq(t, h, "POST", "/_api/v1/actions/read", `{"path":"/mem/action.md"}`)
	if w.Code != 200 {
		t.Fatalf("read action status %d: %s", w.Code, w.Body.String())
	}
	m = decodeJSON(t, w)
	if m["content"] != "hello from action" {
		t.Fatalf("unexpected content: %v", m["content"])
	}
}

func TestAPIActionExec(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AllowExecActions = true
	h, _ := newTestHandlerWithConfig(t, cfg)

	w := doReq(t, h, "POST", "/_api/v1/actions/exec", `{"command":"go","args":["env","GOOS"]}`)
	if w.Code != 200 {
		t.Fatalf("exec action status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["exit_code"].(float64) != 0 {
		t.Fatalf("expected exit_code 0, got %v", m["exit_code"])
	}
	stdout := strings.TrimSpace(m["stdout"].(string))
	if stdout == "" {
		t.Fatal("expected stdout from go env GOOS")
	}
	stderr, ok := m["stderr"]
	if !ok {
		t.Fatal("expected stderr key in exec response")
	}
	if stderr.(string) != "" {
		t.Fatalf("expected empty stderr, got %q", stderr)
	}
}

func TestAPIActionExecDeniedByPolicy(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AllowExecActions = true
	cfg.ActionPolicy = config.ActionPolicy{
		AllowedExecCommands: []string{"git"},
	}
	h, _ := newTestHandlerWithConfig(t, cfg)

	w := doReq(t, h, "POST", "/_api/v1/actions/exec", `{"command":"go","args":["env","GOOS"],"cwd":"."}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "denied" {
		t.Fatalf("expected denied error, got %v", m["error"])
	}
}

func TestAPIActionExecUsesInjectedService(t *testing.T) {
	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })

	mem := memory.New(e)
	providers := map[string]provider.Provider{
		mem.Prefix(): mem,
	}
	v := vfs.New(e, "base", providers)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handlerCfg := config.DefaultConfig()
	handlerCfg.AllowExecActions = true
	handlerCfg.ActionPolicy = config.ActionPolicy{
		AllowedExecCommands: []string{"git"},
	}
	actionCfg := config.DefaultConfig()
	actionCfg.AllowExecActions = true
	actionCfg.ActionPolicy = config.ActionPolicy{
		AllowedExecCommands: []string{"go"},
	}

	h := NewWithDependencies(v, e, handlerCfg, action.New(actionCfg, v, e), logger)
	w := doReq(t, h, "POST", "/_api/v1/actions/exec", `{"command":"go","args":["env","GOOS"]}`)
	if w.Code != http.StatusOK {
		t.Fatalf("expected injected action service to allow exec, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIActionExecReturnsResultPayloadOnFailure(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.AllowExecActions = true
	h, _ := newTestHandlerWithConfig(t, cfg)
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}

	body := fmt.Sprintf(`{"command":%q,"args":["-test.run=TestAPIExecHelperProcess","--"],"env":{"SLATE_API_TEST_HELPER":"1","SLATE_API_TEST_HELPER_MODE":"exit","SLATE_API_TEST_HELPER_CODE":"7"}}`, exe)
	w := doReq(t, h, "POST", "/_api/v1/actions/exec", body)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 with exec result payload, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["exit_code"].(float64) != 7 {
		t.Fatalf("expected exit_code 7, got %v", m["exit_code"])
	}
}

func TestAPIActionExecDisabledByDefault(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "POST", "/_api/v1/actions/exec", `{"command":"go","args":["env","GOOS"]}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "denied" {
		t.Fatalf("expected denied error, got %v", m["error"])
	}
}

func TestAPIRejectsUnknownJSONFields(t *testing.T) {
	wCfg := config.DefaultConfig()
	wCfg.AllowExecActions = true
	h, _ := newTestHandlerWithConfig(t, wCfg)

	w := doReq(t, h, "POST", "/_api/v1/actions/exec", `{"command":"go","args":["env","GOOS"],"bogus":true}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_request" {
		t.Fatalf("expected invalid_request, got %v", m["error"])
	}
}

func TestAPIActionHTTPDisabledByDefault(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "POST", "/_api/v1/actions/http", `{"method":"GET","url":"https://example.com"}`)
	if w.Code != 403 {
		t.Fatalf("expected 403, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAPIActionHTTPEnabled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok from test server"))
	}))
	defer server.Close()

	cfg := config.DefaultConfig()
	cfg.AllowHTTPActions = true
	h, _ := newTestHandlerWithConfig(t, cfg)

	w := doReq(t, h, "POST", "/_api/v1/actions/http", `{"method":"GET","url":"`+server.URL+`"}`)
	if w.Code != 200 {
		t.Fatalf("http action status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["status_code"].(float64) != 200 {
		t.Fatalf("expected 200, got %v", m["status_code"])
	}
	if m["body"] != "ok from test server" {
		t.Fatalf("unexpected body: %v", m["body"])
	}
}

func TestAPIActionLogsSanitizeHTTPQueryStrings(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()

	cfg := config.DefaultConfig()
	cfg.AllowHTTPActions = true
	h, _ := newTestHandlerWithConfig(t, cfg)

	rawURL := server.URL + "/download?token=secret&sig=abc"
	body := fmt.Sprintf(`{"method":"GET","url":%q}`, rawURL)
	w := doReq(t, h, "POST", "/_api/v1/actions/http", body)
	if w.Code != http.StatusOK {
		t.Fatalf("http action status %d: %s", w.Code, w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/actions/logs", "")
	if w.Code != http.StatusOK {
		t.Fatalf("actions/logs status %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "token=") || strings.Contains(w.Body.String(), "sig=") {
		t.Fatalf("expected sanitized action logs, got: %s", w.Body.String())
	}

	w = doReq(t, h, "GET", "/_api/v1/audit", "")
	if w.Code != http.StatusOK {
		t.Fatalf("audit status %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "token=") || strings.Contains(w.Body.String(), "sig=") {
		t.Fatalf("expected sanitized audit output, got: %s", w.Body.String())
	}
}

func TestAPIAuditAndActionLogs(t *testing.T) {
	h, _ := newTestHandler(t)

	doReq(t, h, "PUT", "/_api/v1/files/mem/audit.md", "hello")
	doReq(t, h, "POST", "/_api/v1/actions/read", `{"path":"/mem/audit.md"}`)

	w := doReq(t, h, "GET", "/_api/v1/actions/logs", "")
	if w.Code != 200 {
		t.Fatalf("actions/logs status %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	actions := m["actions"].([]any)
	if len(actions) < 1 {
		t.Fatal("expected at least one action log entry")
	}

	w = doReq(t, h, "GET", "/_api/v1/audit", "")
	if w.Code != 200 {
		t.Fatalf("audit status %d: %s", w.Code, w.Body.String())
	}
	m = decodeJSON(t, w)
	events := m["events"].([]any)
	if len(events) < 2 {
		t.Fatalf("expected at least 2 audit events, got %d", len(events))
	}
}

func TestAPINotFound(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "GET", "/_api/v1/files/mem/nonexistent.md", "")
	if w.Code != 404 {
		t.Fatalf("expected 404, got %d", w.Code)
	}
	m := decodeJSON(t, w)
	if m["error"] != "not_found" {
		t.Fatalf("expected not_found, got %v", m["error"])
	}
	if m["path"] != "/mem/nonexistent.md" {
		t.Fatalf("expected path in response, got %v", m["path"])
	}
}

func TestAPIInvalidPathErrorShape(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "POST", "/_api/v1/actions/read", `{"path":"/mem/../bad.md"}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_path" {
		t.Fatalf("expected invalid_path, got %v", m["error"])
	}
}

func TestAPIUnknownProviderPathHintsMemPrefix(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "PUT", "/_api/v1/files/taskrunner/investigation.md", "hello")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_path" {
		t.Fatalf("expected invalid_path, got %v", m["error"])
	}
	msg, _ := m["message"].(string)
	if !strings.Contains(msg, "/mem/...") {
		t.Fatalf("expected /mem hint in message, got %q", msg)
	}
	if m["path"] != "/taskrunner/investigation.md" {
		t.Fatalf("unexpected path detail: %v", m["path"])
	}
}

func TestAPIHistoryUnknownProviderPathHintsMemPrefix(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "GET", "/_api/v1/history/taskrunner/investigation.md", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
	}
	m := decodeJSON(t, w)
	if m["error"] != "invalid_path" {
		t.Fatalf("expected invalid_path, got %v", m["error"])
	}
	msg, _ := m["message"].(string)
	if !strings.Contains(msg, "/mem/...") {
		t.Fatalf("expected /mem hint in message, got %q", msg)
	}
}

func TestAPIVersionMissingCommit(t *testing.T) {
	h, _ := newTestHandler(t)

	w := doReq(t, h, "GET", "/_api/v1/version/mem/test.md", "")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Code)
	}
	m := decodeJSON(t, w)
	if m["error"] != "missing_parameter" {
		t.Fatalf("expected missing_parameter, got %v", m["error"])
	}
	if m["parameter"] != "commit" {
		t.Fatalf("expected parameter=commit, got %v", m["parameter"])
	}
}

func TestAPILimitIsCapped(t *testing.T) {
	h, _ := newTestHandler(t)

	for i := range 10 {
		doReq(t, h, "PUT", "/_api/v1/files/mem/cap.md", strings.Repeat("a", i+1))
	}

	w := doReq(t, h, "GET", "/_api/v1/history/mem/cap.md?limit=999999", "")
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	m := decodeJSON(t, w)
	commits := m["commits"].([]any)
	if len(commits) != 10 {
		t.Fatalf("expected 10 commits, got %d", len(commits))
	}
}

func TestAPIExecHelperProcess(t *testing.T) {
	if os.Getenv("SLATE_API_TEST_HELPER") != "1" {
		return
	}

	switch os.Getenv("SLATE_API_TEST_HELPER_MODE") {
	case "exit":
		code := 1
		if _, err := fmt.Sscanf(os.Getenv("SLATE_API_TEST_HELPER_CODE"), "%d", &code); err != nil {
			code = 1
		}
		fmt.Fprintln(os.Stderr, "api helper exit")
		os.Exit(code)
	default:
		os.Exit(0)
	}
}
