package state

import "database/sql"

type Revision struct {
	Commit    Commit
	Content   []byte
	Exists    bool
	Size      int64
	Timestamp string
}

func (e *Engine) LatestCommitForPath(sessionID, path string) (Commit, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return Commit{}, err
	}
	if err := e.beginRead(); err != nil {
		return Commit{}, err
	}
	defer e.endRead()

	revision, err := e.queryLatestRevisionEffective(sessionID, path)
	if err == sql.ErrNoRows {
		return Commit{}, ErrNotFound
	}
	if err != nil {
		return Commit{}, err
	}
	return revision.Commit, nil
}

func (e *Engine) RevisionAt(sessionID, path string, commitID CommitID) (Revision, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return Revision{}, err
	}
	if err := e.beginRead(); err != nil {
		return Revision{}, err
	}
	defer e.endRead()

	var revision Revision
	var parentID string
	err = e.reader.QueryRow(`
		SELECT c.id, COALESCE(c.parent_id, ''), c.session_id, c.path, c.op, c.timestamp,
		       fe.content, fe.size
		FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.commit_id = ? AND fe.path = ? AND c.session_id IN (?, 'base')`,
		commitID, path, sessionID,
	).Scan(
		&revision.Commit.ID,
		&parentID,
		&revision.Commit.SessionID,
		&revision.Commit.Path,
		&revision.Commit.Op,
		&revision.Commit.Timestamp,
		&revision.Content,
		&revision.Size,
	)
	if err == sql.ErrNoRows {
		return Revision{}, ErrNotFound
	}
	if err != nil {
		return Revision{}, err
	}
	revision.Commit.ParentID = parentID
	revision.Exists = revision.Commit.Op != "delete"
	revision.Timestamp = revision.Commit.Timestamp
	if !revision.Exists {
		revision.Content = nil
		revision.Size = 0
	}
	return revision, nil
}
