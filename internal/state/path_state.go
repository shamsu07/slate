package state

import (
	"database/sql"
	"fmt"
)

type RevisionMeta struct {
	Commit    Commit `json:"commit"`
	Exists    bool   `json:"exists"`
	Size      int64  `json:"size"`
	Timestamp string `json:"timestamp"`
}

type PathState struct {
	Path               string        `json:"path"`
	Workspace          string        `json:"workspace"`
	Effective          RevisionMeta  `json:"effective"`
	LatestVisible      RevisionMeta  `json:"latest_visible"`
	WorkspaceLatest    *RevisionMeta `json:"workspace_latest,omitempty"`
	BaseLatest         *RevisionMeta `json:"base_latest,omitempty"`
	Shadowed           bool          `json:"shadowed"`
	ShadowingNewerBase bool          `json:"shadowing_newer_base"`
	Warning            string        `json:"warning,omitempty"`
}

func (e *Engine) CurrentCommitForPath(sessionID, path string) (Commit, error) {
	return e.LatestCommitForPath(sessionID, path)
}

func (e *Engine) LatestVisibleCommitForPath(sessionID, path string) (Commit, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return Commit{}, err
	}
	if err := e.beginRead(); err != nil {
		return Commit{}, err
	}
	defer e.endRead()

	commit, err := e.queryLatestRevisionVisible(sessionID, path, 0)
	if err != nil {
		return Commit{}, err
	}
	return commit.Commit, nil
}

func (e *Engine) CurrentMinusNForPath(sessionID, path string, n int) (CommitID, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return "", err
	}
	if n < 0 {
		return "", ErrNotFound
	}

	current, err := e.CurrentCommitForPath(sessionID, path)
	if err != nil {
		return "", err
	}
	if n == 0 {
		return current.ID, nil
	}

	currentID := current.ID
	for i := 0; i < n; i++ {
		revision, err := e.RevisionAt(sessionID, path, currentID)
		if err != nil {
			return "", err
		}
		if revision.Commit.ParentID == "" {
			return "", ErrNotFound
		}
		currentID = revision.Commit.ParentID
	}
	return currentID, nil
}

func (e *Engine) PathState(sessionID, path string) (PathState, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return PathState{}, err
	}
	if err := e.beginRead(); err != nil {
		return PathState{}, err
	}
	defer e.endRead()

	effective, err := e.queryLatestRevisionEffective(sessionID, path)
	if err != nil {
		if err == sql.ErrNoRows {
			return PathState{}, ErrNotFound
		}
		return PathState{}, err
	}

	latestVisible, err := e.queryLatestRevisionVisible(sessionID, path, 0)
	if err != nil {
		if err == sql.ErrNoRows {
			return PathState{}, ErrNotFound
		}
		return PathState{}, err
	}

	workspaceLatest, workspaceErr := e.queryLatestRevisionForWorkspace(sessionID, path)
	if workspaceErr != nil && workspaceErr != sql.ErrNoRows {
		return PathState{}, workspaceErr
	}
	baseLatest, baseErr := e.queryLatestRevisionForWorkspace(BaseWorkspaceID, path)
	if baseErr != nil && baseErr != sql.ErrNoRows {
		return PathState{}, baseErr
	}

	state := PathState{
		Path:          path,
		Workspace:     sessionID,
		Effective:     effective,
		LatestVisible: latestVisible,
	}
	if workspaceErr == nil && workspaceLatest.Commit.ID != "" {
		state.WorkspaceLatest = &workspaceLatest
	}
	if baseErr == nil && baseLatest.Commit.ID != "" {
		state.BaseLatest = &baseLatest
	}

	if sessionID != BaseWorkspaceID && state.WorkspaceLatest != nil && state.BaseLatest != nil && state.Effective.Commit.SessionID == sessionID {
		state.Shadowed = true
		if state.LatestVisible.Commit.ID != state.Effective.Commit.ID && state.LatestVisible.Commit.SessionID == BaseWorkspaceID {
			state.ShadowingNewerBase = true
			state.Warning = fmt.Sprintf("workspace-local revision hides newer base revision %s from %s", state.LatestVisible.Commit.ID, BaseWorkspaceID)
		} else {
			state.Warning = fmt.Sprintf("workspace-local revision shadows base revision %s", state.BaseLatest.Commit.ID)
		}
	}

	return state, nil
}

func (e *Engine) queryLatestRevisionEffective(sessionID, path string) (RevisionMeta, error) {
	var revision RevisionMeta
	var parentID string
	err := e.reader.QueryRow(`
		SELECT c.id, COALESCE(c.parent_id, ''), c.session_id, c.path, c.op, c.timestamp, fe.size
		FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.path = ? AND fe.session_id IN (?, 'base')
		ORDER BY CASE WHEN fe.session_id = ? THEN 0 ELSE 1 END, fe.id DESC
		LIMIT 1`,
		path, sessionID, sessionID,
	).Scan(&revision.Commit.ID, &parentID, &revision.Commit.SessionID, &revision.Commit.Path, &revision.Commit.Op, &revision.Commit.Timestamp, &revision.Size)
	if err != nil {
		return RevisionMeta{}, err
	}
	revision.Commit.ParentID = parentID
	revision.Exists = revision.Commit.Op != "delete"
	revision.Timestamp = revision.Commit.Timestamp
	return revision, nil
}

func (e *Engine) queryLatestRevisionVisible(sessionID, path string, offset int) (RevisionMeta, error) {
	var revision RevisionMeta
	var parentID string
	err := e.reader.QueryRow(`
		SELECT c.id, COALESCE(c.parent_id, ''), c.session_id, c.path, c.op, c.timestamp, fe.size
		FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.path = ? AND fe.session_id IN (?, 'base')
		ORDER BY c.timestamp DESC, c.id DESC
		LIMIT 1 OFFSET ?`,
		path, sessionID, offset,
	).Scan(&revision.Commit.ID, &parentID, &revision.Commit.SessionID, &revision.Commit.Path, &revision.Commit.Op, &revision.Commit.Timestamp, &revision.Size)
	if err != nil {
		return RevisionMeta{}, err
	}
	revision.Commit.ParentID = parentID
	revision.Exists = revision.Commit.Op != "delete"
	revision.Timestamp = revision.Commit.Timestamp
	return revision, nil
}

func (e *Engine) queryLatestRevisionForWorkspace(sessionID, path string) (RevisionMeta, error) {
	var revision RevisionMeta
	var parentID string
	err := e.reader.QueryRow(`
		SELECT c.id, COALESCE(c.parent_id, ''), c.session_id, c.path, c.op, c.timestamp, fe.size
		FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.path = ? AND fe.session_id = ?
		ORDER BY fe.id DESC
		LIMIT 1`,
		path, sessionID,
	).Scan(&revision.Commit.ID, &parentID, &revision.Commit.SessionID, &revision.Commit.Path, &revision.Commit.Op, &revision.Commit.Timestamp, &revision.Size)
	if err != nil {
		return RevisionMeta{}, err
	}
	revision.Commit.ParentID = parentID
	revision.Exists = revision.Commit.Op != "delete"
	revision.Timestamp = revision.Commit.Timestamp
	return revision, nil
}
