package vfs

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/textdiff"
)

const defaultWatchPollInterval = 250 * time.Millisecond

type FileSnapshot struct {
	Path     string         `json:"path"`
	Exists   bool           `json:"exists"`
	CommitID state.CommitID `json:"commit_id,omitempty"`
	Size     int64          `json:"size,omitempty"`
	ModTime  string         `json:"mod_time,omitempty"`
}

type ResolvedRevision struct {
	Ref             string         `json:"ref"`
	CommitID        state.CommitID `json:"commit_id,omitempty"`
	Exists          bool           `json:"exists"`
	Content         []byte         `json:"-"`
	Timestamp       string         `json:"timestamp,omitempty"`
	SourceWorkspace string         `json:"source_workspace,omitempty"`
	Op              string         `json:"op,omitempty"`
}

type DiffResult struct {
	Path      string           `json:"path"`
	From      ResolvedRevision `json:"from"`
	To        ResolvedRevision `json:"to"`
	PathState *state.PathState `json:"path_state,omitempty"`
	Diff      string           `json:"diff"`
	Empty     bool             `json:"empty"`
	Degraded  bool             `json:"degraded"`
}

func (v *VFS) Snapshot(path string) (FileSnapshot, error) {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return FileSnapshot{}, err
	}
	if _, ok := parseHistoryPath(path); ok {
		return FileSnapshot{}, fmt.Errorf("%w: watch does not support history paths", state.ErrPathInvalid)
	}
	if err := v.ValidateWorkspacePath(path); err != nil {
		return FileSnapshot{}, err
	}
	if v.IsDir(path) {
		return FileSnapshot{}, fmt.Errorf("%w: watch only supports files", state.ErrPathInvalid)
	}

	commit, err := v.engine.LatestCommitForPath(v.sessionID, path)
	if err == state.ErrNotFound {
		return FileSnapshot{Path: path}, nil
	}
	if err != nil {
		return FileSnapshot{}, err
	}

	revision, err := v.engine.RevisionAt(v.sessionID, path, commit.ID)
	if err != nil {
		return FileSnapshot{}, err
	}
	return FileSnapshot{
		Path:     path,
		Exists:   revision.Exists,
		CommitID: revision.Commit.ID,
		Size:     revision.Size,
		ModTime:  revision.Timestamp,
	}, nil
}

func (v *VFS) WaitForChange(ctx context.Context, path, sinceCommit string, timeout time.Duration) (FileSnapshot, bool, error) {
	path = cleanPath(path)
	if timeout < 0 {
		return FileSnapshot{}, false, fmt.Errorf("%w: timeout must be >= 0", state.ErrPathInvalid)
	}

	baseline, err := v.Snapshot(path)
	if err != nil {
		return FileSnapshot{}, false, err
	}
	if commitID := strings.TrimSpace(sinceCommit); commitID != "" {
		revision, err := v.engine.RevisionAt(v.sessionID, path, state.CommitID(commitID))
		if err != nil {
			return FileSnapshot{}, false, fmt.Errorf("%w: unknown since_commit %q", state.ErrPathInvalid, commitID)
		}
		if revision.Commit.SessionID != v.sessionID && revision.Commit.SessionID != state.BaseWorkspaceID {
			return FileSnapshot{}, false, fmt.Errorf("%w: since_commit %q is not visible in workspace %q", state.ErrPathInvalid, commitID, v.sessionID)
		}
		baseline = FileSnapshot{
			Path:     path,
			Exists:   revision.Exists,
			CommitID: revision.Commit.ID,
			Size:     revision.Size,
			ModTime:  revision.Timestamp,
		}
	}

	deadline := time.Time{}
	if timeout > 0 {
		deadline = time.Now().Add(timeout)
	}

	for {
		current, err := v.Snapshot(path)
		if err != nil {
			return FileSnapshot{}, false, err
		}
		if !baseline.equal(current) {
			return current, false, nil
		}
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return current, true, nil
		}

		select {
		case <-ctx.Done():
			return current, false, ctx.Err()
		case <-time.After(defaultWatchPollInterval):
		}
	}
}

func (v *VFS) Diff(path, fromRef, toRef string) (DiffResult, error) {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return DiffResult{}, err
	}
	if err := v.ValidateWorkspacePath(path); err != nil {
		return DiffResult{}, err
	}
	if v.IsDir(path) {
		return DiffResult{}, fmt.Errorf("%w: diff only supports files", state.ErrPathInvalid)
	}
	if fromRef == "" {
		fromRef = "CURRENT~1"
	}
	if toRef == "" {
		toRef = "CURRENT"
	}

	from, err := v.resolveRevision(path, fromRef)
	if err != nil {
		return DiffResult{}, err
	}
	to, err := v.resolveRevision(path, toRef)
	if err != nil {
		return DiffResult{}, err
	}

	diffText, degraded := textdiff.UnifiedWithStatus(
		fmt.Sprintf("%s (%s)", path, from.Ref),
		fmt.Sprintf("%s (%s)", path, to.Ref),
		from.Content,
		to.Content,
	)
	result := DiffResult{
		Path:     path,
		From:     from,
		To:       to,
		Diff:     diffText,
		Empty:    bytes.Equal(from.Content, to.Content) && from.Exists == to.Exists,
		Degraded: degraded,
	}
	if pathState, err := v.PathState(path); err == nil {
		result.PathState = &pathState
	} else if err != nil && err != state.ErrNotFound {
		return DiffResult{}, err
	}
	return result, nil
}

func (v *VFS) resolveRevision(path, ref string) (ResolvedRevision, error) {
	ref = normalizeRevisionRef(ref)
	if ref == "EMPTY" {
		return ResolvedRevision{Ref: ref, Exists: false}, nil
	}

	commitID, err := resolveRevisionCommit(v.engine, v.sessionID, path, ref)
	if err != nil {
		return ResolvedRevision{}, err
	}
	revision, err := v.engine.RevisionAt(v.sessionID, path, commitID)
	if err != nil {
		return ResolvedRevision{}, err
	}
	return ResolvedRevision{
		Ref:             ref,
		CommitID:        revision.Commit.ID,
		Exists:          revision.Exists,
		Content:         revision.Content,
		Timestamp:       revision.Timestamp,
		SourceWorkspace: revision.Commit.SessionID,
		Op:              revision.Commit.Op,
	}, nil
}

func resolveRevisionCommit(engine *state.Engine, sessionID, path, ref string) (state.CommitID, error) {
	switch {
	case ref == "CURRENT":
		return engine.CurrentMinusNForPath(sessionID, path, 0)
	case strings.HasPrefix(ref, "CURRENT~"):
		n, err := parseCurrentOffset(ref)
		if err != nil {
			return "", err
		}
		return engine.CurrentMinusNForPath(sessionID, path, n)
	case ref == "HEAD":
		return engine.HeadMinusNForPath(sessionID, path, 0)
	case strings.HasPrefix(ref, "HEAD~"):
		n, err := parseHeadOffset(ref)
		if err != nil {
			return "", err
		}
		return engine.HeadMinusNForPath(sessionID, path, n)
	default:
		return state.CommitID(ref), nil
	}
}

func normalizeRevisionRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "CURRENT"
	}
	upper := strings.ToUpper(ref)
	switch {
	case upper == "CURRENT":
		return "CURRENT"
	case strings.HasPrefix(upper, "CURRENT~"):
		return upper
	case upper == "EMPTY":
		return "EMPTY"
	case strings.HasPrefix(upper, "HEAD~"):
		return upper
	case upper == "HEAD":
		return "HEAD"
	default:
		return ref
	}
}

func parseCurrentOffset(ref string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(ref, "CURRENT~"))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: invalid revision %q", state.ErrPathInvalid, ref)
	}
	return n, nil
}

func parseHeadOffset(ref string) (int, error) {
	n, err := strconv.Atoi(strings.TrimPrefix(ref, "HEAD~"))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w: invalid revision %q", state.ErrPathInvalid, ref)
	}
	return n, nil
}

func (s FileSnapshot) equal(other FileSnapshot) bool {
	return s.Exists == other.Exists && s.CommitID == other.CommitID
}
