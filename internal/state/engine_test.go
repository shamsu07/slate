package state

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })
	return e
}

func TestWriteRead(t *testing.T) {
	e := newTestEngine(t)

	_, err := e.Write("base", "/mem/test.md", []byte("hello"))
	if err != nil {
		t.Fatalf("write: %v", err)
	}

	data, err := e.Read("base", "/mem/test.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("got %q, want %q", data, "hello")
	}
}

func TestWorkspaceWriteReadIsolation(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Write("base", "/mem/shared.md", []byte("base")); err != nil {
		t.Fatalf("base write: %v", err)
	}
	if _, err := e.Write("agent-a", "/mem/shared.md", []byte("agent-a")); err != nil {
		t.Fatalf("workspace write: %v", err)
	}

	if data, err := e.Read("base", "/mem/shared.md"); err != nil || string(data) != "base" {
		t.Fatalf("expected base content, got %q err=%v", data, err)
	}
	if data, err := e.Read("agent-a", "/mem/shared.md"); err != nil || string(data) != "agent-a" {
		t.Fatalf("expected agent-a content, got %q err=%v", data, err)
	}
	if data, err := e.Read("agent-b", "/mem/shared.md"); err != nil || string(data) != "base" {
		t.Fatalf("expected agent-b to inherit base content, got %q err=%v", data, err)
	}
}

func TestListWorkspaces(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Write("agent-b", "/mem/b.md", []byte("b")); err != nil {
		t.Fatalf("agent-b write: %v", err)
	}
	if _, err := e.Write("agent-a", "/mem/a.md", []byte("a")); err != nil {
		t.Fatalf("agent-a write: %v", err)
	}

	workspaces, err := e.ListWorkspaces()
	if err != nil {
		t.Fatalf("list workspaces: %v", err)
	}
	if len(workspaces) != 3 {
		t.Fatalf("expected 3 workspaces, got %d", len(workspaces))
	}
	if workspaces[0].ID != BaseWorkspaceID || workspaces[1].ID != "agent-a" || workspaces[2].ID != "agent-b" {
		t.Fatalf("unexpected workspace order: %+v", workspaces)
	}
}

func TestReadNotFound(t *testing.T) {
	e := newTestEngine(t)

	_, err := e.Read("base", "/mem/nope.md")
	if err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestWriteOverwrite(t *testing.T) {
	e := newTestEngine(t)

	e.Write("base", "/mem/f.md", []byte("v1"))
	e.Write("base", "/mem/f.md", []byte("v2"))

	data, _ := e.Read("base", "/mem/f.md")
	if string(data) != "v2" {
		t.Fatalf("got %q, want %q", data, "v2")
	}
}

func TestDelete(t *testing.T) {
	e := newTestEngine(t)

	e.Write("base", "/mem/f.md", []byte("data"))
	e.Delete("base", "/mem/f.md")

	_, err := e.Read("base", "/mem/f.md")
	if err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestList(t *testing.T) {
	e := newTestEngine(t)

	e.Write("base", "/mem/a.md", []byte("a"))
	e.Write("base", "/mem/b.md", []byte("b"))
	e.Write("base", "/mem/sub/c.md", []byte("c"))

	entries, err := e.List("base", "/mem")
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	if !names["a.md"] || !names["b.md"] || !names["sub"] {
		t.Fatalf("unexpected entries: %v", entries)
	}
}

func TestStat(t *testing.T) {
	e := newTestEngine(t)

	e.Write("base", "/mem/f.md", []byte("hello"))

	meta, err := e.Stat("base", "/mem/f.md")
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if meta.Size != 5 {
		t.Fatalf("size = %d, want 5", meta.Size)
	}
}

func TestCommitLog(t *testing.T) {
	e := newTestEngine(t)

	e.Write("base", "/mem/f.md", []byte("v1"))
	e.Write("base", "/mem/f.md", []byte("v2"))
	e.Write("base", "/mem/f.md", []byte("v3"))

	commits, err := e.CommitLog("base", "/mem/f.md", 10)
	if err != nil {
		t.Fatalf("commit log: %v", err)
	}
	if len(commits) != 3 {
		t.Fatalf("got %d commits, want 3", len(commits))
	}
}

func TestReadAt(t *testing.T) {
	e := newTestEngine(t)

	id1, _ := e.Write("base", "/mem/f.md", []byte("v1"))
	e.Write("base", "/mem/f.md", []byte("v2"))

	data, err := e.ReadAt("base", "/mem/f.md", id1)
	if err != nil {
		t.Fatalf("read at: %v", err)
	}
	if string(data) != "v1" {
		t.Fatalf("got %q, want %q", data, "v1")
	}
}

func TestReadAtHonorsWorkspaceScope(t *testing.T) {
	e := newTestEngine(t)

	baseID, err := e.Write("base", "/mem/f.md", []byte("base"))
	if err != nil {
		t.Fatalf("base write: %v", err)
	}
	agentID, err := e.Write("agent-a", "/mem/f.md", []byte("agent-a"))
	if err != nil {
		t.Fatalf("agent write: %v", err)
	}

	if data, err := e.ReadAt("agent-a", "/mem/f.md", agentID); err != nil || string(data) != "agent-a" {
		t.Fatalf("expected agent-a revision, got %q err=%v", data, err)
	}
	if data, err := e.ReadAt("agent-a", "/mem/f.md", baseID); err != nil || string(data) != "base" {
		t.Fatalf("expected base revision fallback, got %q err=%v", data, err)
	}
	if _, err := e.ReadAt("base", "/mem/f.md", agentID); err != ErrNotFound {
		t.Fatalf("expected base workspace to reject agent-a commit, got %v", err)
	}
	if _, err := e.ReadAt("agent-b", "/mem/f.md", agentID); err != ErrNotFound {
		t.Fatalf("expected agent-b workspace to reject agent-a commit, got %v", err)
	}
}

func TestHeadMinusNForPath(t *testing.T) {
	e := newTestEngine(t)

	// Interleave writes to two files: a, b, a, b, a
	idA1, _ := e.Write("base", "/mem/a.md", []byte("a1"))
	e.Write("base", "/mem/b.md", []byte("b1"))
	idA2, _ := e.Write("base", "/mem/a.md", []byte("a2"))
	e.Write("base", "/mem/b.md", []byte("b2"))
	e.Write("base", "/mem/a.md", []byte("a3"))

	// HEAD~1 for a.md should be a2 (second most recent for that file)
	got, err := e.HeadMinusNForPath("base", "/mem/a.md", 1)
	if err != nil {
		t.Fatalf("head-1 for path: %v", err)
	}
	if got != idA2 {
		t.Fatalf("HEAD~1 for a.md: got %s, want %s", got, idA2)
	}

	// HEAD~2 for a.md should be a1
	got, err = e.HeadMinusNForPath("base", "/mem/a.md", 2)
	if err != nil {
		t.Fatalf("head-2 for path: %v", err)
	}
	if got != idA1 {
		t.Fatalf("HEAD~2 for a.md: got %s, want %s", got, idA1)
	}

	// HEAD~3 for a.md should not exist
	_, err = e.HeadMinusNForPath("base", "/mem/a.md", 3)
	if err != ErrNotFound {
		t.Fatalf("expected ErrNotFound for HEAD~3, got %v", err)
	}
}

func TestCurrentMinusNForPathFollowsEffectiveLineage(t *testing.T) {
	e := newTestEngine(t)

	baseV1, err := e.Write("base", "/mem/shared.md", []byte("base-v1"))
	if err != nil {
		t.Fatalf("write base v1: %v", err)
	}
	workerV1, err := e.Write("worker-a", "/mem/shared.md", []byte("worker-v1"))
	if err != nil {
		t.Fatalf("write worker v1: %v", err)
	}
	if _, err := e.Write("base", "/mem/shared.md", []byte("base-v2")); err != nil {
		t.Fatalf("write base v2: %v", err)
	}

	current, err := e.CurrentMinusNForPath("worker-a", "/mem/shared.md", 0)
	if err != nil {
		t.Fatalf("current commit: %v", err)
	}
	if current != workerV1 {
		t.Fatalf("current commit: got %s want %s", current, workerV1)
	}

	parent, err := e.CurrentMinusNForPath("worker-a", "/mem/shared.md", 1)
	if err != nil {
		t.Fatalf("current~1: %v", err)
	}
	if parent != baseV1 {
		t.Fatalf("current~1: got %s want %s", parent, baseV1)
	}

	head, err := e.HeadMinusNForPath("worker-a", "/mem/shared.md", 0)
	if err != nil {
		t.Fatalf("head: %v", err)
	}
	if head == current {
		t.Fatalf("expected latest visible head to differ from current effective commit")
	}
}

func TestPathStateMarksShadowingNewerBase(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Write("base", "/mem/shared.md", []byte("base-v1")); err != nil {
		t.Fatalf("write base v1: %v", err)
	}
	if _, err := e.Write("worker-a", "/mem/shared.md", []byte("worker-v1")); err != nil {
		t.Fatalf("write worker v1: %v", err)
	}
	if _, err := e.Write("base", "/mem/shared.md", []byte("base-v2")); err != nil {
		t.Fatalf("write base v2: %v", err)
	}

	pathState, err := e.PathState("worker-a", "/mem/shared.md")
	if err != nil {
		t.Fatalf("path state: %v", err)
	}
	if pathState.Effective.Commit.SessionID != "worker-a" {
		t.Fatalf("expected worker-a effective commit, got %s", pathState.Effective.Commit.SessionID)
	}
	if pathState.LatestVisible.Commit.SessionID != BaseWorkspaceID {
		t.Fatalf("expected base latest visible commit, got %s", pathState.LatestVisible.Commit.SessionID)
	}
	if !pathState.Shadowed {
		t.Fatal("expected shadowed=true")
	}
	if !pathState.ShadowingNewerBase {
		t.Fatal("expected shadowing_newer_base=true")
	}
	if !strings.Contains(pathState.Warning, "newer base revision") {
		t.Fatalf("expected warning to mention newer base revision, got %q", pathState.Warning)
	}
}

func TestConcurrentWritesSamePath(t *testing.T) {
	e := newTestEngine(t)

	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range 10 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = e.Write("base", "/mem/shared.md", []byte(fmt.Sprintf("v%d", i)))
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("goroutine %d write error: %v", i, err)
		}
	}

	// Should be readable without error
	data, err := e.Read("base", "/mem/shared.md")
	if err != nil {
		t.Fatalf("read after concurrent writes: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("expected non-empty data")
	}
}

func TestConcurrentReadWrite(t *testing.T) {
	e := newTestEngine(t)

	// Seed initial data
	e.Write("base", "/mem/f.md", []byte("initial"))

	var wg sync.WaitGroup

	// Writer goroutine
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 20 {
			e.Write("base", "/mem/f.md", []byte(fmt.Sprintf("v%d", i)))
		}
	}()

	// Reader goroutines
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				_, _ = e.Read("base", "/mem/f.md")
			}
		}()
	}

	wg.Wait()

	// Final read should succeed
	_, err := e.Read("base", "/mem/f.md")
	if err != nil {
		t.Fatalf("read after concurrent ops: %v", err)
	}
}

func TestRecordActionAndAudit(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Write("base", "/mem/audit.md", []byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := e.RecordAction(ActionLog{
		SessionID:  "base",
		ActionType: "read",
		Target:     "/mem/audit.md",
		Status:     "ok",
		InputJSON:  `{"path":"/mem/audit.md"}`,
		OutputJSON: `{"size":5}`,
		StartedAt:  "2026-01-01T00:00:00Z",
		FinishedAt: "2026-01-01T00:00:01Z",
		DurationMS: 1000,
	}); err != nil {
		t.Fatalf("record action: %v", err)
	}

	logs, err := e.ListActionLogs("base", 10)
	if err != nil {
		t.Fatalf("list action logs: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 action log, got %d", len(logs))
	}
	if logs[0].ActionType != "read" {
		t.Fatalf("expected action type read, got %q", logs[0].ActionType)
	}

	audit, err := e.ListAudit("base", 10)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if len(audit) < 2 {
		t.Fatalf("expected at least 2 audit events, got %d", len(audit))
	}

	stats, err := e.GetStats("base")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.ActionCount != 1 {
		t.Fatalf("expected action count 1, got %d", stats.ActionCount)
	}
	if !stats.LatestCommit.Present {
		t.Fatal("expected latest commit metadata")
	}
	if stats.LatestCommit.Path != "/mem/audit.md" || stats.LatestCommit.Op != "write" {
		t.Fatalf("unexpected latest commit metadata: %+v", stats.LatestCommit)
	}
	if !stats.LatestAction.Present {
		t.Fatal("expected latest action metadata")
	}
	if stats.LatestAction.ActionType != "read" || stats.LatestAction.Target != "/mem/audit.md" {
		t.Fatalf("unexpected latest action metadata: %+v", stats.LatestAction)
	}
}

func TestRecordActionSanitizesHTTPAuditURLs(t *testing.T) {
	e := newTestEngine(t)

	rawURL := "https://example.com/download?token=secret&sig=abc#frag"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if err := e.RecordAction(ActionLog{
		SessionID:  "base",
		ActionType: "http",
		Target:     rawURL,
		Status:     "error",
		InputJSON:  `{"method":"GET","url":"` + rawURL + `"}`,
		ErrorText:  `Get "` + rawURL + `": context deadline exceeded`,
		StartedAt:  now,
		FinishedAt: now,
	}); err != nil {
		t.Fatalf("record action: %v", err)
	}

	logs, err := e.ListActionLogs("base", 10)
	if err != nil {
		t.Fatalf("list action logs: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 action log, got %d", len(logs))
	}
	if strings.Contains(logs[0].Target, "token=") {
		t.Fatalf("expected sanitized target, got %q", logs[0].Target)
	}
	if strings.Contains(logs[0].InputJSON, "token=") {
		t.Fatalf("expected sanitized input json, got %q", logs[0].InputJSON)
	}
	if strings.Contains(logs[0].ErrorText, "token=") {
		t.Fatalf("expected sanitized error text, got %q", logs[0].ErrorText)
	}

	stats, err := e.GetStats("base")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if strings.Contains(stats.LatestAction.Target, "token=") {
		t.Fatalf("expected sanitized latest action target, got %q", stats.LatestAction.Target)
	}
}

func TestListActionLogsSanitizesLegacyHTTPRows(t *testing.T) {
	e := newTestEngine(t)

	if err := ensureSession(e.writer, "base"); err != nil {
		t.Fatalf("ensure session: %v", err)
	}
	rawURL := "https://example.com/download?token=secret&sig=abc"
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := e.writer.Exec(`
		INSERT INTO action_logs (
			session_id, action_type, target, status,
			input_json, output_json, error_text,
			started_at, finished_at, duration_ms
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"base",
		"http",
		rawURL,
		"ok",
		`{"method":"GET","url":"`+rawURL+`"}`,
		"",
		`Get "`+rawURL+`": context deadline exceeded`,
		now,
		now,
		0,
	); err != nil {
		t.Fatalf("insert raw action log: %v", err)
	}

	logs, err := e.ListActionLogs("base", 10)
	if err != nil {
		t.Fatalf("list action logs: %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("expected 1 action log, got %d", len(logs))
	}
	if strings.Contains(logs[0].Target, "token=") || strings.Contains(logs[0].InputJSON, "token=") || strings.Contains(logs[0].ErrorText, "token=") {
		t.Fatalf("expected sanitized legacy log, got %+v", logs[0])
	}
}

func TestRecordActionConcurrentWithWrite(t *testing.T) {
	e := newTestEngine(t)

	var wg sync.WaitGroup
	errs := make(chan error, 64)

	for i := range 25 {
		i := i
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, err := e.Write("base", "/mem/concurrent.md", []byte(fmt.Sprintf("write-%d", i)))
			errs <- err
		}()
		go func() {
			defer wg.Done()
			now := time.Now().UTC().Format(time.RFC3339Nano)
			err := e.RecordAction(ActionLog{
				SessionID:  "base",
				ActionType: "write",
				Target:     "/mem/concurrent.md",
				Status:     "ok",
				StartedAt:  now,
				FinishedAt: now,
			})
			errs <- err
		}()
	}

	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent write/action failed: %v", err)
		}
	}
}

func TestWriteWaitsForBusyDatabaseAcrossEngines(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "slate.db")

	holder, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open holder: %v", err)
	}
	defer holder.Close()

	peer, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open peer: %v", err)
	}
	defer peer.Close()

	tx, err := holder.writer.Begin()
	if err != nil {
		t.Fatalf("begin holder tx: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO sessions (id) VALUES (?)`, "lock-holder"); err != nil {
		_ = tx.Rollback()
		t.Fatalf("lock holder write: %v", err)
	}

	start := time.Now()
	done := make(chan error, 1)
	go func() {
		_, err := peer.Write("base", "/mem/parallel.md", []byte("hello"))
		done <- err
	}()

	time.Sleep(150 * time.Millisecond)
	if err := tx.Commit(); err != nil {
		t.Fatalf("commit holder tx: %v", err)
	}

	if err := <-done; err != nil {
		t.Fatalf("peer write failed while waiting for lock: %v", err)
	}
	if elapsed := time.Since(start); elapsed < 150*time.Millisecond {
		t.Fatalf("expected peer write to wait for lock release, elapsed=%s", elapsed)
	}

	data, err := holder.Read("base", "/mem/parallel.md")
	if err != nil {
		t.Fatalf("read parallel write: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("unexpected parallel write content: %q", data)
	}
}

func TestGetStatsAfterClose(t *testing.T) {
	e := newTestEngine(t)

	if err := e.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if _, err := e.GetStats("base"); err != ErrClosed {
		t.Fatalf("expected ErrClosed, got %v", err)
	}
}

func TestGetStatsExcludesDeletedFiles(t *testing.T) {
	e := newTestEngine(t)

	if _, err := e.Write("base", "/mem/keep.md", []byte("keep")); err != nil {
		t.Fatalf("write keep: %v", err)
	}
	if _, err := e.Write("base", "/mem/delete.md", []byte("delete")); err != nil {
		t.Fatalf("write delete: %v", err)
	}
	if _, err := e.Delete("base", "/mem/delete.md"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	stats, err := e.GetStats("base")
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats.FileCount != 1 {
		t.Fatalf("expected file count 1, got %d", stats.FileCount)
	}
}

func TestPrefixUpperBoundEdgeCases(t *testing.T) {
	if got := prefixUpperBound(""); got != "\xff" {
		t.Fatalf("prefixUpperBound(empty) = %q", got)
	}
	if got := prefixUpperBound("\xff"); got != "\xff\x00" {
		t.Fatalf("prefixUpperBound(0xff) = %q", got)
	}
	if got := prefixUpperBound("/mem/"); got <= "/mem/" {
		t.Fatalf("expected upper bound greater than prefix, got %q", got)
	}
}

func TestOpenSetsSchemaVersionOnFreshDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "slate.db")
	e, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	version, err := schemaVersion(e.writer)
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != SchemaVersion() {
		t.Fatalf("version = %d, want %d", version, SchemaVersion())
	}
}

func TestOpenAdoptsLegacySchemaVersion(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := db.Exec(schemaMigrations[0].sql); err != nil {
		_ = db.Close()
		t.Fatalf("seed legacy schema: %v", err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 0`); err != nil {
		_ = db.Close()
		t.Fatalf("reset user_version: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	e, err := Open(dbPath)
	if err != nil {
		t.Fatalf("open migrated db: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	version, err := schemaVersion(e.writer)
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if version != SchemaVersion() {
		t.Fatalf("version = %d, want %d", version, SchemaVersion())
	}
}
