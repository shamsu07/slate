package state

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

const (
	BaseWorkspaceID = "base"
	maxWorkspaceLen = 64
)

var ErrWorkspaceInvalid = errors.New("invalid workspace")

func NormalizeWorkspaceID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return BaseWorkspaceID
	}
	return id
}

func ValidateWorkspaceID(id string) error {
	id = NormalizeWorkspaceID(id)
	if len(id) > maxWorkspaceLen {
		return fmt.Errorf("%w: workspace id exceeds %d characters", ErrWorkspaceInvalid, maxWorkspaceLen)
	}
	for i, r := range id {
		if i == 0 {
			if !isWorkspaceAlphaNum(r) {
				return fmt.Errorf("%w: workspace id must start with a letter or digit", ErrWorkspaceInvalid)
			}
			continue
		}
		if !isWorkspaceAlphaNum(r) && r != '-' && r != '_' && r != '.' {
			return fmt.Errorf("%w: workspace id may only contain letters, digits, '.', '-', and '_'", ErrWorkspaceInvalid)
		}
	}
	return nil
}

func normalizeAndValidateWorkspaceID(id string) (string, error) {
	id = NormalizeWorkspaceID(id)
	if err := ValidateWorkspaceID(id); err != nil {
		return "", err
	}
	return id, nil
}

func isWorkspaceAlphaNum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func ensureSession(db execer, workspaceID string) error {
	if workspaceID == BaseWorkspaceID {
		return nil
	}
	if _, err := db.Exec(`INSERT OR IGNORE INTO sessions (id) VALUES (?)`, workspaceID); err != nil {
		return fmt.Errorf("ensure workspace %q: %w", workspaceID, err)
	}
	return nil
}

type execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

type WorkspaceInfo struct {
	ID        string `json:"id"`
	CreatedAt string `json:"created_at,omitempty"`
}

func (e *Engine) ListWorkspaces() ([]WorkspaceInfo, error) {
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	rows, err := e.reader.Query(`
		SELECT id, created_at
		FROM sessions
		WHERE COALESCE(closed_at, '') = ''
		ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, id ASC`,
		BaseWorkspaceID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var workspaces []WorkspaceInfo
	for rows.Next() {
		var info WorkspaceInfo
		if err := rows.Scan(&info.ID, &info.CreatedAt); err != nil {
			return nil, err
		}
		workspaces = append(workspaces, info)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return workspaces, nil
}
