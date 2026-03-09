package vfs

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
)

type stubProvider struct {
	prefix string
}

func (p stubProvider) Prefix() string { return p.prefix }

func (p stubProvider) Stat(sessionID, relPath string) (*state.FileMeta, error) {
	return nil, state.ErrNotFound
}

func (p stubProvider) List(sessionID, dirPath string) ([]state.DirEntry, error) {
	return nil, state.ErrNotFound
}

func (p stubProvider) Read(sessionID, relPath string) ([]byte, error) {
	return nil, state.ErrNotFound
}

func (p stubProvider) Write(sessionID, relPath string, data []byte) (state.CommitID, error) {
	return "", state.ErrNotFound
}

func (p stubProvider) Delete(sessionID, relPath string) (state.CommitID, error) {
	return "", state.ErrNotFound
}

func newTestVFS(t *testing.T) *VFS {
	t.Helper()
	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { e.Close() })

	mem := memory.New(e)
	providers := map[string]provider.Provider{
		mem.Prefix(): mem,
	}
	return New(e, "base", providers)
}

func TestVFSRootList(t *testing.T) {
	v := newTestVFS(t)

	entries, err := v.List("/")
	if err != nil {
		t.Fatalf("list root: %v", err)
	}

	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	if !names["mem"] {
		t.Fatal("expected 'mem' in root listing")
	}
	if !names[".history"] {
		t.Fatal("expected '.history' in root listing")
	}
}

func TestVFSWriteRead(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/test.md", []byte("hello")); err != nil {
		t.Fatalf("write: %v", err)
	}

	data, err := v.Read("/mem/test.md")
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(data) != "hello" {
		t.Fatalf("got %q, want %q", data, "hello")
	}
}

func TestVFSWorkspaceIsolation(t *testing.T) {
	v := newTestVFS(t)
	agentA := v.WithSession("agent-a")
	agentB := v.WithSession("agent-b")

	if err := v.Write("/mem/shared.md", []byte("base")); err != nil {
		t.Fatalf("base write: %v", err)
	}
	if err := agentA.Write("/mem/shared.md", []byte("agent-a")); err != nil {
		t.Fatalf("agent-a write: %v", err)
	}

	if data, err := v.Read("/mem/shared.md"); err != nil || string(data) != "base" {
		t.Fatalf("expected base content, got %q err=%v", data, err)
	}
	if data, err := agentA.Read("/mem/shared.md"); err != nil || string(data) != "agent-a" {
		t.Fatalf("expected agent-a content, got %q err=%v", data, err)
	}
	if data, err := agentB.Read("/mem/shared.md"); err != nil || string(data) != "base" {
		t.Fatalf("expected agent-b to inherit base content, got %q err=%v", data, err)
	}
}

func TestVFSDelete(t *testing.T) {
	v := newTestVFS(t)

	v.Write("/mem/f.md", []byte("data"))
	if err := v.Delete("/mem/f.md"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	_, err := v.Read("/mem/f.md")
	if err != state.ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestVFSList(t *testing.T) {
	v := newTestVFS(t)

	v.Write("/mem/a.md", []byte("a"))
	v.Write("/mem/b.md", []byte("b"))

	entries, err := v.List("/mem")
	if err != nil {
		t.Fatalf("list: %v", err)
	}

	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	if !names["a.md"] || !names["b.md"] {
		t.Fatalf("unexpected entries: %v", entries)
	}
}

func TestVFSStat(t *testing.T) {
	v := newTestVFS(t)

	v.Write("/mem/f.md", []byte("hello"))

	meta, err := v.Stat("/mem/f.md")
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if meta.Size != 5 {
		t.Fatalf("size = %d, want 5", meta.Size)
	}
}

func TestVFSIsDir(t *testing.T) {
	v := newTestVFS(t)

	if !v.IsDir("/") {
		t.Fatal("/ should be dir")
	}
	if !v.IsDir("/mem") {
		t.Fatal("/mem should be dir")
	}

	v.Write("/mem/f.md", []byte("x"))
	if v.IsDir("/mem/f.md") {
		t.Fatal("/mem/f.md should not be dir")
	}
}

func TestVFSRename(t *testing.T) {
	v := newTestVFS(t)

	v.Write("/mem/old.md", []byte("content"))

	if err := v.Rename("/mem/old.md", "/mem/new.md"); err != nil {
		t.Fatalf("rename: %v", err)
	}

	_, err := v.Read("/mem/old.md")
	if err != state.ErrNotFound {
		t.Fatalf("old file should be gone")
	}

	data, err := v.Read("/mem/new.md")
	if err != nil {
		t.Fatalf("read new: %v", err)
	}
	if string(data) != "content" {
		t.Fatalf("got %q", data)
	}
}

func TestVFSNoProviderError(t *testing.T) {
	v := newTestVFS(t)

	_, err := v.Read("/unknown/f.md")
	if err == nil {
		t.Fatal("expected error for unknown provider")
	}
	if !errors.Is(err, state.ErrPathInvalid) {
		t.Fatalf("expected ErrPathInvalid, got %v", err)
	}
	if !strings.Contains(err.Error(), "/mem/...") {
		t.Fatalf("expected /mem hint in error, got %v", err)
	}
	if !strings.Contains(err.Error(), "/unknown/f.md") {
		t.Fatalf("expected path in error, got %v", err)
	}
}

func TestVFSHistoryReadOnly(t *testing.T) {
	v := newTestVFS(t)

	err := v.Write("/.history/HEAD~1/mem/f.md", []byte("x"))
	if err == nil {
		t.Fatal("expected error writing to history")
	}

	err = v.Delete("/.history/HEAD~1/mem/f.md")
	if err == nil {
		t.Fatal("expected error deleting from history")
	}
}

func TestVFSHistoryList(t *testing.T) {
	v := newTestVFS(t)

	entries, err := v.List("/.history")
	if err != nil {
		t.Fatalf("list history: %v", err)
	}
	if len(entries) != maxHistoryN {
		t.Fatalf("got %d entries, want %d", len(entries), maxHistoryN)
	}
	if entries[0].Name != "HEAD~1" {
		t.Fatalf("first entry = %s, want HEAD~1", entries[0].Name)
	}
}

func TestVFSHistoryProviderListIsSorted(t *testing.T) {
	e, err := state.Open(":memory:")
	if err != nil {
		t.Fatalf("open engine: %v", err)
	}
	t.Cleanup(func() { _ = e.Close() })

	mem := memory.New(e)
	providers := map[string]provider.Provider{
		"zeta":       stubProvider{prefix: "zeta"},
		mem.Prefix(): mem,
		"alpha":      stubProvider{prefix: "alpha"},
	}
	v := New(e, "base", providers)

	entries, err := v.List("/.history/HEAD~1")
	if err != nil {
		t.Fatalf("list history providers: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3", len(entries))
	}
	if entries[0].Name != "alpha" || entries[1].Name != "mem" || entries[2].Name != "zeta" {
		t.Fatalf("unexpected provider order: %+v", entries)
	}
}

func TestVFSHistoryRead(t *testing.T) {
	v := newTestVFS(t)

	v.Write("/mem/f.md", []byte("v1"))
	v.Write("/mem/f.md", []byte("v2"))

	// HEAD~1 should give us v1
	data, err := v.Read("/.history/HEAD~1/mem/f.md")
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	if string(data) != "v1" {
		t.Fatalf("got %q, want %q", data, "v1")
	}
}

func TestVFSDiff(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/diff.md", []byte("one\nsame\n")); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	if err := v.Write("/mem/diff.md", []byte("two\nsame\n")); err != nil {
		t.Fatalf("write v2: %v", err)
	}

	result, err := v.Diff("/mem/diff.md", "HEAD~1", "HEAD")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !strings.Contains(result.Diff, "-one") || !strings.Contains(result.Diff, "+two") {
		t.Fatalf("unexpected diff output: %s", result.Diff)
	}
	if result.Degraded {
		t.Fatal("did not expect degraded diff for small inputs")
	}
}

func TestVFSDiffRejectsHiddenCommit(t *testing.T) {
	v := newTestVFS(t)
	agentA := v.WithSession("agent-a")
	agentB := v.WithSession("agent-b")

	if err := v.Write("/mem/shared.md", []byte("base\n")); err != nil {
		t.Fatalf("write base: %v", err)
	}
	if err := agentA.Write("/mem/shared.md", []byte("agent-a\n")); err != nil {
		t.Fatalf("write agent-a: %v", err)
	}

	agentCommit, err := v.engine.LatestCommitForPath("agent-a", "/mem/shared.md")
	if err != nil {
		t.Fatalf("latest commit: %v", err)
	}

	if _, err := agentB.Diff("/mem/shared.md", string(agentCommit.ID), "HEAD"); !errors.Is(err, state.ErrNotFound) {
		t.Fatalf("expected hidden commit to be rejected, got %v", err)
	}
}

func TestVFSDiffDefaultsToCurrentLineage(t *testing.T) {
	v := newTestVFS(t)
	worker := v.WithSession("worker-a")

	if err := v.Write("/mem/shared.md", []byte("base-v1\n")); err != nil {
		t.Fatalf("write base v1: %v", err)
	}
	if err := worker.Write("/mem/shared.md", []byte("worker-v1\n")); err != nil {
		t.Fatalf("write worker v1: %v", err)
	}
	if err := v.Write("/mem/shared.md", []byte("base-v2\n")); err != nil {
		t.Fatalf("write base v2: %v", err)
	}

	result, err := worker.Diff("/mem/shared.md", "", "")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if result.From.Ref != "CURRENT~1" || result.To.Ref != "CURRENT" {
		t.Fatalf("unexpected default refs: %+v", result)
	}
	if !strings.Contains(result.Diff, "-base-v1") || !strings.Contains(result.Diff, "+worker-v1") {
		t.Fatalf("unexpected diff output: %s", result.Diff)
	}
	if result.PathState == nil || !result.PathState.ShadowingNewerBase {
		t.Fatalf("expected path state to report newer base shadowing, got %+v", result.PathState)
	}
	if result.To.SourceWorkspace != "worker-a" {
		t.Fatalf("expected current revision from worker-a, got %s", result.To.SourceWorkspace)
	}
}

func TestVFSDiffMarksDegradedForLargeInputs(t *testing.T) {
	v := newTestVFS(t)

	var from strings.Builder
	var to strings.Builder
	for i := 0; i < 2001; i++ {
		from.WriteString("a-line\n")
		to.WriteString("b-line\n")
	}

	if err := v.Write("/mem/diff-large.md", []byte(from.String())); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	if err := v.Write("/mem/diff-large.md", []byte(to.String())); err != nil {
		t.Fatalf("write v2: %v", err)
	}

	result, err := v.Diff("/mem/diff-large.md", "HEAD~1", "HEAD")
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !result.Degraded {
		t.Fatal("expected degraded diff flag for large inputs")
	}
}

func TestVFSWaitForChange(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/watch.md", []byte("v1")); err != nil {
		t.Fatalf("write v1: %v", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = v.Write("/mem/watch.md", []byte("v2"))
	}()

	snapshot, timedOut, err := v.WaitForChange(context.Background(), "/mem/watch.md", "", time.Second)
	if err != nil {
		t.Fatalf("wait for change: %v", err)
	}
	if timedOut {
		t.Fatal("expected change before timeout")
	}
	if !snapshot.Exists || snapshot.CommitID == "" {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
}

func TestVFSWaitForChangeSinceDeleteCommitWaitsForRecreate(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/watch-delete.md", []byte("v1")); err != nil {
		t.Fatalf("write v1: %v", err)
	}
	deleteCommit, err := v.engine.Delete(v.sessionID, "/mem/watch-delete.md")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}

	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = v.Write("/mem/watch-delete.md", []byte("v2"))
	}()

	start := time.Now()
	snapshot, timedOut, err := v.WaitForChange(context.Background(), "/mem/watch-delete.md", string(deleteCommit), time.Second)
	if err != nil {
		t.Fatalf("wait for change: %v", err)
	}
	if timedOut {
		t.Fatal("expected change before timeout")
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatalf("wait returned before the file changed: %+v", snapshot)
	}
	if !snapshot.Exists || snapshot.CommitID == deleteCommit {
		t.Fatalf("expected recreated file snapshot, got %+v", snapshot)
	}
}

func TestVFSWaitForChangeRejectsUnknownSinceCommit(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/watch-invalid.md", []byte("v1")); err != nil {
		t.Fatalf("write v1: %v", err)
	}

	_, _, err := v.WaitForChange(context.Background(), "/mem/watch-invalid.md", "missing-commit", time.Second)
	if err == nil {
		t.Fatal("expected error for unknown since_commit")
	}
	if !errors.Is(err, state.ErrPathInvalid) {
		t.Fatalf("expected ErrPathInvalid, got %v", err)
	}
	if !strings.Contains(err.Error(), "since_commit") {
		t.Fatalf("expected since_commit detail, got %v", err)
	}
}

func TestVFSHistoryPerFile(t *testing.T) {
	v := newTestVFS(t)

	// Interleave writes to a.md and b.md
	v.Write("/mem/a.md", []byte("a1"))
	v.Write("/mem/b.md", []byte("b1"))
	v.Write("/mem/a.md", []byte("a2"))
	v.Write("/mem/b.md", []byte("b2"))

	// HEAD~1 for a.md should be a1 (per-file), not affected by b.md writes
	data, err := v.Read("/.history/HEAD~1/mem/a.md")
	if err != nil {
		t.Fatalf("read history a.md HEAD~1: %v", err)
	}
	if string(data) != "a1" {
		t.Fatalf("a.md HEAD~1: got %q, want %q", data, "a1")
	}

	// HEAD~1 for b.md should be b1
	data, err = v.Read("/.history/HEAD~1/mem/b.md")
	if err != nil {
		t.Fatalf("read history b.md HEAD~1: %v", err)
	}
	if string(data) != "b1" {
		t.Fatalf("b.md HEAD~1: got %q, want %q", data, "b1")
	}
}

func TestVFSPathValidation(t *testing.T) {
	v := newTestVFS(t)

	// Null byte
	err := v.Write("/mem/bad\x00file.md", []byte("x"))
	if err == nil {
		t.Fatal("expected error for null byte in path")
	}

	// Path traversal
	_, err = v.Read("/mem/../etc/passwd")
	if err == nil {
		t.Fatal("expected error for .. in path")
	}
}

func TestVFSSearch(t *testing.T) {
	v := newTestVFS(t)

	if err := v.Write("/mem/a.md", []byte("hello\nneedle here\nbye")); err != nil {
		t.Fatalf("write a.md: %v", err)
	}
	if err := v.Write("/mem/notes/b.md", []byte("needle once\nneedle twice")); err != nil {
		t.Fatalf("write b.md: %v", err)
	}

	matches, err := v.Search("/mem", "needle", 10)
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("got %d matches, want 3", len(matches))
	}
	if matches[0].Path != "/mem/a.md" || matches[0].Line != 2 {
		t.Fatalf("unexpected first match: %+v", matches[0])
	}
	if matches[1].Path != "/mem/notes/b.md" || matches[1].Line != 1 {
		t.Fatalf("unexpected second match: %+v", matches[1])
	}
	if matches[2].Path != "/mem/notes/b.md" || matches[2].Line != 2 {
		t.Fatalf("unexpected third match: %+v", matches[2])
	}
}

func TestVFSSearchRejectsHistoryPath(t *testing.T) {
	v := newTestVFS(t)

	_, err := v.Search("/.history/HEAD~1/mem", "needle", 10)
	if err == nil {
		t.Fatal("expected error for history search")
	}
	if !errors.Is(err, state.ErrPathInvalid) {
		t.Fatalf("expected ErrPathInvalid, got %v", err)
	}
}
