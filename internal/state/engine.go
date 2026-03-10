package state

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"
)

const (
	sqliteBusyTimeoutMS   = 5000
	sqliteBusyRetryDelay  = 50 * time.Millisecond
	sqliteBusyRetryMaxTry = 20
)

type Engine struct {
	writer  *sql.DB
	reader  *sql.DB
	writeMu sync.Mutex
	lifeMu  sync.RWMutex
	closed  bool
}

func Open(dbPath string) (*Engine, error) {
	// For :memory: databases, use a shared cache URI so reader and writer
	// access the same in-memory database.
	writerDSN := sqliteDSN(dbPath,
		fmt.Sprintf("_busy_timeout=%d", sqliteBusyTimeoutMS),
		"_journal_mode=WAL",
		"_synchronous=NORMAL",
		"cache=shared",
	)
	readerDSN := sqliteDSN(dbPath,
		fmt.Sprintf("_busy_timeout=%d", sqliteBusyTimeoutMS),
		"_journal_mode=WAL",
		"mode=ro",
		"cache=shared",
	)
	if dbPath == ":memory:" {
		writerDSN = fmt.Sprintf("file::memory:?cache=shared&_busy_timeout=%d&_journal_mode=WAL&_synchronous=NORMAL", sqliteBusyTimeoutMS)
		readerDSN = fmt.Sprintf("file::memory:?cache=shared&_busy_timeout=%d&mode=ro", sqliteBusyTimeoutMS)
	}

	writer, err := sql.Open("sqlite3", writerDSN)
	if err != nil {
		return nil, fmt.Errorf("open writer: %w", err)
	}
	writer.SetMaxOpenConns(1)

	if err := applyMigrations(writer); err != nil {
		writer.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}

	// Tune writer
	for _, pragma := range []string{
		fmt.Sprintf("PRAGMA busy_timeout=%d", sqliteBusyTimeoutMS),
		"PRAGMA mmap_size=268435456",
		"PRAGMA cache_size=-65536",
	} {
		if _, err := writer.Exec(pragma); err != nil {
			writer.Close()
			return nil, fmt.Errorf("apply writer pragma %q: %w", pragma, err)
		}
	}

	reader, err := sql.Open("sqlite3", readerDSN)
	if err != nil {
		writer.Close()
		return nil, fmt.Errorf("open reader: %w", err)
	}
	reader.SetMaxOpenConns(4)

	for _, pragma := range []string{
		fmt.Sprintf("PRAGMA busy_timeout=%d", sqliteBusyTimeoutMS),
		"PRAGMA mmap_size=268435456",
		"PRAGMA cache_size=-65536",
	} {
		if _, err := reader.Exec(pragma); err != nil {
			reader.Close()
			writer.Close()
			return nil, fmt.Errorf("apply reader pragma %q: %w", pragma, err)
		}
	}

	return &Engine{writer: writer, reader: reader}, nil
}

func sqliteDSN(dbPath string, params ...string) string {
	sep := "?"
	if strings.Contains(dbPath, "?") {
		sep = "&"
	}
	return dbPath + sep + strings.Join(params, "&")
}

func (e *Engine) Close() error {
	e.lifeMu.Lock()
	defer e.lifeMu.Unlock()
	if e.closed {
		return nil
	}
	e.closed = true
	if err := e.reader.Close(); err != nil {
		_ = e.writer.Close()
		return err
	}
	return e.writer.Close()
}

func (e *Engine) Read(sessionID, path string) ([]byte, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	var content []byte
	var op string
	err = e.reader.QueryRow(`
		SELECT fe.content, c.op FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.path = ? AND fe.session_id IN (?, 'base')
		ORDER BY CASE WHEN fe.session_id = ? THEN 0 ELSE 1 END, fe.id DESC
		LIMIT 1`,
		path, sessionID, sessionID,
	).Scan(&content, &op)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if op == "delete" {
		return nil, ErrNotFound
	}
	return content, nil
}

func (e *Engine) Write(sessionID, path string, data []byte) (CommitID, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return "", err
	}
	if err := e.beginWrite(); err != nil {
		return "", err
	}
	defer e.endWrite()

	return e.withWriteTx(func(tx *sql.Tx) (CommitID, error) {
		if err := ensureSession(tx, sessionID); err != nil {
			return "", err
		}

		now := time.Now().UTC()
		parentID, err := latestCommitID(tx, sessionID, path)
		if err != nil {
			return "", err
		}
		commitID := computeCommitID(sessionID, parentID, path, "write", hashContent(data), now)

		_, err = tx.Exec(`INSERT INTO commits (id, parent_id, session_id, path, op, timestamp) VALUES (?, NULLIF(?, ''), ?, ?, 'write', ?)`,
			commitID, parentID, sessionID, path, now.Format(time.RFC3339Nano))
		if err != nil {
			return "", err
		}

		_, err = tx.Exec(`INSERT INTO file_entries (commit_id, session_id, path, content, size) VALUES (?, ?, ?, ?, ?)`,
			commitID, sessionID, path, data, len(data))
		if err != nil {
			return "", err
		}

		return commitID, nil
	})
}

func (e *Engine) Delete(sessionID, path string) (CommitID, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return "", err
	}
	if err := e.beginWrite(); err != nil {
		return "", err
	}
	defer e.endWrite()

	return e.withWriteTx(func(tx *sql.Tx) (CommitID, error) {
		if err := ensureSession(tx, sessionID); err != nil {
			return "", err
		}

		now := time.Now().UTC()
		parentID, err := latestCommitID(tx, sessionID, path)
		if err != nil {
			return "", err
		}
		h := sha256.Sum256(nil)
		commitID := computeCommitID(sessionID, parentID, path, "delete", h[:], now)

		_, err = tx.Exec(`INSERT INTO commits (id, parent_id, session_id, path, op, timestamp) VALUES (?, NULLIF(?, ''), ?, ?, 'delete', ?)`,
			commitID, parentID, sessionID, path, now.Format(time.RFC3339Nano))
		if err != nil {
			return "", err
		}

		_, err = tx.Exec(`INSERT INTO file_entries (commit_id, session_id, path, content, size) VALUES (?, ?, ?, NULL, 0)`,
			commitID, sessionID, path)
		if err != nil {
			return "", err
		}

		return commitID, nil
	})
}

func (e *Engine) List(sessionID, dirPath string) ([]DirEntry, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	dirPath = strings.TrimSuffix(dirPath, "/") + "/"
	if dirPath == "/" {
		dirPath = "/"
	}

	upper := prefixUpperBound(dirPath)
	rows, err := e.reader.Query(`
		WITH latest AS (
			SELECT fe.path, fe.size, c.op, c.timestamp,
				ROW_NUMBER() OVER (PARTITION BY fe.path ORDER BY CASE WHEN fe.session_id = ? THEN 0 ELSE 1 END, fe.id DESC) as rn
			FROM file_entries fe
			JOIN commits c ON fe.commit_id = c.id
			WHERE fe.session_id IN (?, 'base')
			  AND fe.path >= ? AND fe.path < ?
		)
		SELECT path, size, op, timestamp FROM latest WHERE rn = 1 AND op = 'write'`,
		sessionID, sessionID, dirPath, upper,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := make(map[string]bool)
	var entries []DirEntry

	for rows.Next() {
		var fullPath, op, modTime string
		var size int64
		if err := rows.Scan(&fullPath, &size, &op, &modTime); err != nil {
			return nil, err
		}

		rel := strings.TrimPrefix(fullPath, dirPath)
		if rel == "" {
			continue
		}

		parts := strings.SplitN(rel, "/", 2)
		name := parts[0]
		isDir := len(parts) > 1

		if seen[name] {
			continue
		}
		seen[name] = true
		entries = append(entries, DirEntry{Name: name, IsDir: isDir, Size: size, ModTime: modTime})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Name == entries[j].Name {
			return !entries[i].IsDir && entries[j].IsDir
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

func (e *Engine) Stat(sessionID, path string) (*FileMeta, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	var meta FileMeta
	var op string
	err = e.reader.QueryRow(`
		SELECT fe.path, fe.size, fe.created_at, fe.commit_id, c.op, c.timestamp
		FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.path = ? AND fe.session_id IN (?, 'base')
		ORDER BY CASE WHEN fe.session_id = ? THEN 0 ELSE 1 END, fe.id DESC
		LIMIT 1`,
		path, sessionID, sessionID,
	).Scan(&meta.Path, &meta.Size, &meta.CreatedAt, &meta.CommitID, &op, &meta.ModTime)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if op == "delete" {
		return nil, ErrNotFound
	}
	return &meta, nil
}

func (e *Engine) CommitLog(sessionID, path string, limit int) ([]Commit, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	rows, err := e.reader.Query(`
		SELECT id, COALESCE(parent_id, ''), session_id, path, op, timestamp
		FROM commits
		WHERE path = ? AND session_id IN (?, 'base')
		ORDER BY timestamp DESC, id DESC
		LIMIT ?`,
		path, sessionID, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var commits []Commit
	for rows.Next() {
		var c Commit
		if err := rows.Scan(&c.ID, &c.ParentID, &c.SessionID, &c.Path, &c.Op, &c.Timestamp); err != nil {
			return nil, err
		}
		commits = append(commits, c)
	}
	return commits, rows.Err()
}

func (e *Engine) ReadAt(sessionID, path string, commitID CommitID) ([]byte, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	var content []byte
	var op string
	err = e.reader.QueryRow(`
		SELECT fe.content, c.op FROM file_entries fe
		JOIN commits c ON fe.commit_id = c.id
		WHERE fe.commit_id = ? AND fe.path = ? AND c.session_id IN (?, 'base')`,
		commitID, path, sessionID,
	).Scan(&content, &op)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if op == "delete" {
		return nil, ErrNotFound
	}
	return content, nil
}

func (e *Engine) Restore(sessionID, path string, commitID CommitID) (CommitID, int, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return "", 0, err
	}
	data, err := e.ReadAt(sessionID, path, commitID)
	if err != nil {
		return "", 0, err
	}
	restoredID, err := e.Write(sessionID, path, data)
	if err != nil {
		return "", 0, err
	}
	return restoredID, len(data), nil
}

func (e *Engine) HeadMinusNForPath(sessionID, path string, n int) (CommitID, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return "", err
	}
	if err := e.beginRead(); err != nil {
		return "", err
	}
	defer e.endRead()

	var id string
	err = e.reader.QueryRow(`
		SELECT id FROM commits
		WHERE path = ? AND session_id IN (?, 'base')
		ORDER BY timestamp DESC, id DESC
		LIMIT 1 OFFSET ?`,
		path, sessionID, n,
	).Scan(&id)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return id, err
}

func latestCommitID(tx *sql.Tx, sessionID, path string) (string, error) {
	var id string
	err := tx.QueryRow(`
		SELECT id FROM commits
		WHERE path = ? AND session_id IN (?, 'base')
		ORDER BY timestamp DESC, id DESC LIMIT 1`,
		path, sessionID,
	).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

type Stats struct {
	FileCount      int
	CommitCount    int
	ActionCount    int
	LatestCommitAt string
	LatestActionAt string
	LatestCommit   StatsCommit
	LatestAction   StatsAction
}

type StatsCommit struct {
	Present   bool
	ID        CommitID
	Path      string
	Op        string
	Timestamp string
}

type StatsAction struct {
	Present    bool
	ActionType string
	Target     string
	Status     string
	FinishedAt string
}

func (e *Engine) GetStats(sessionID string) (Stats, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return Stats{}, err
	}
	if err := e.beginRead(); err != nil {
		return Stats{}, err
	}
	defer e.endRead()

	var s Stats
	if err := e.reader.QueryRow(`
		WITH latest AS (
			SELECT fe.path, c.op,
				ROW_NUMBER() OVER (
					PARTITION BY fe.path
					ORDER BY CASE WHEN fe.session_id = ? THEN 0 ELSE 1 END, fe.id DESC
				) AS rn
			FROM file_entries fe
			JOIN commits c ON fe.commit_id = c.id
			WHERE fe.session_id IN (?, 'base')
		)
		SELECT COUNT(*) FROM latest WHERE rn = 1 AND op = 'write'`, sessionID, sessionID).Scan(&s.FileCount); err != nil {
		return Stats{}, err
	}
	if err := e.reader.QueryRow(`
		SELECT COUNT(*) FROM commits
		WHERE session_id IN (?, 'base')`, sessionID).Scan(&s.CommitCount); err != nil {
		return Stats{}, err
	}
	if err := e.reader.QueryRow(`
		SELECT COUNT(*) FROM action_logs
		WHERE session_id IN (?, 'base')`, sessionID).Scan(&s.ActionCount); err != nil {
		return Stats{}, err
	}
	if err := e.reader.QueryRow(`
		SELECT COALESCE(MAX(timestamp), '') FROM commits
		WHERE session_id IN (?, 'base')`, sessionID).Scan(&s.LatestCommitAt); err != nil {
		return Stats{}, err
	}
	if err := e.reader.QueryRow(`
		SELECT COALESCE(MAX(finished_at), '') FROM action_logs
		WHERE session_id IN (?, 'base')`, sessionID).Scan(&s.LatestActionAt); err != nil {
		return Stats{}, err
	}
	switch err := e.reader.QueryRow(`
		SELECT id, path, op, timestamp FROM commits
		WHERE session_id IN (?, 'base')
		ORDER BY timestamp DESC, id DESC
		LIMIT 1`, sessionID).Scan(&s.LatestCommit.ID, &s.LatestCommit.Path, &s.LatestCommit.Op, &s.LatestCommit.Timestamp); {
	case err == nil:
		s.LatestCommit.Present = true
	case err != sql.ErrNoRows:
		return Stats{}, err
	}
	switch err := e.reader.QueryRow(`
		SELECT action_type, target, status, finished_at FROM action_logs
		WHERE session_id IN (?, 'base')
		ORDER BY finished_at DESC, id DESC
		LIMIT 1`, sessionID).Scan(&s.LatestAction.ActionType, &s.LatestAction.Target, &s.LatestAction.Status, &s.LatestAction.FinishedAt); {
	case err == nil:
		if s.LatestAction.ActionType == "http" {
			s.LatestAction.Target = sanitizeAuditURL(s.LatestAction.Target)
		}
		s.LatestAction.Present = true
	case err != sql.ErrNoRows:
		return Stats{}, err
	}
	return s, nil
}

var (
	ErrClosed      = errors.New("engine closed")
	ErrNotFound    = errors.New("not found")
	ErrPathInvalid = errors.New("invalid path")
)

// prefixUpperBound returns the smallest string greater than all strings with the given prefix.
// Used to replace LIKE prefix queries with range scans for better index usage.
func prefixUpperBound(s string) string {
	if s == "" {
		return "\xff"
	}
	b := []byte(s)
	for i := len(b) - 1; i >= 0; i-- {
		if b[i] != 0xff {
			b[i]++
			return string(b[:i+1])
		}
	}
	return s + "\x00"
}

func (e *Engine) beginRead() error {
	e.lifeMu.RLock()
	if e.closed {
		e.lifeMu.RUnlock()
		return ErrClosed
	}
	return nil
}

func (e *Engine) endRead() {
	e.lifeMu.RUnlock()
}

func (e *Engine) beginWrite() error {
	e.lifeMu.RLock()
	if e.closed {
		e.lifeMu.RUnlock()
		return ErrClosed
	}
	e.writeMu.Lock()
	return nil
}

func (e *Engine) endWrite() {
	e.writeMu.Unlock()
	e.lifeMu.RUnlock()
}

func (e *Engine) withWriteTx(run func(*sql.Tx) (CommitID, error)) (CommitID, error) {
	var lastErr error
	for attempt := 0; attempt < sqliteBusyRetryMaxTry; attempt++ {
		tx, err := e.writer.Begin()
		if err != nil {
			if retrySQLiteBusy(err, attempt) {
				lastErr = err
				continue
			}
			return "", err
		}

		commitID, err := run(tx)
		if err == nil {
			err = tx.Commit()
		}
		if err == nil {
			return commitID, nil
		}
		lastErr = err
		_ = tx.Rollback()
		if retrySQLiteBusy(err, attempt) {
			continue
		}
		return "", err
	}
	return "", lastErr
}

func (e *Engine) retryWrite(run func() error) error {
	var lastErr error
	for attempt := 0; attempt < sqliteBusyRetryMaxTry; attempt++ {
		err := run()
		if err == nil {
			return nil
		}
		lastErr = err
		if retrySQLiteBusy(err, attempt) {
			continue
		}
		return err
	}
	return lastErr
}

func retrySQLiteBusy(err error, attempt int) bool {
	if err == nil || attempt >= sqliteBusyRetryMaxTry-1 || !isSQLiteBusyError(err) {
		return false
	}
	time.Sleep(sqliteBusyRetryDelay)
	return true
}

func isSQLiteBusyError(err error) bool {
	var sqliteErr sqlite3.Error
	if errors.As(err, &sqliteErr) {
		return sqliteErr.Code == sqlite3.ErrBusy || sqliteErr.Code == sqlite3.ErrLocked
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "database is locked") || strings.Contains(message, "database is busy")
}
