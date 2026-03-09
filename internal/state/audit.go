package state

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"
)

type ActionLog struct {
	ID         int64  `json:"id"`
	SessionID  string `json:"session_id"`
	ActionType string `json:"action_type"`
	Target     string `json:"target"`
	Status     string `json:"status"`
	InputJSON  string `json:"input_json,omitempty"`
	OutputJSON string `json:"output_json,omitempty"`
	ErrorText  string `json:"error,omitempty"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	DurationMS int64  `json:"duration_ms"`
}

type AuditEvent struct {
	Kind       string `json:"kind"`
	Timestamp  string `json:"timestamp"`
	Path       string `json:"path,omitempty"`
	CommitID   string `json:"commit_id,omitempty"`
	ActionType string `json:"action_type,omitempty"`
	Target     string `json:"target,omitempty"`
	Status     string `json:"status,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	ErrorText  string `json:"error,omitempty"`
}

func (e *Engine) RecordAction(log ActionLog) error {
	workspaceID, err := normalizeAndValidateWorkspaceID(log.SessionID)
	if err != nil {
		return err
	}
	if err := e.beginWrite(); err != nil {
		return err
	}
	defer e.endWrite()

	log.SessionID = workspaceID
	log = sanitizeActionLog(log)
	return e.retryWrite(func() error {
		if err := ensureSession(e.writer, log.SessionID); err != nil {
			return err
		}
		_, err = e.writer.Exec(`
			INSERT INTO action_logs (
				session_id, action_type, target, status,
				input_json, output_json, error_text,
				started_at, finished_at, duration_ms
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			log.SessionID,
			log.ActionType,
			log.Target,
			log.Status,
			log.InputJSON,
			log.OutputJSON,
			log.ErrorText,
			log.StartedAt,
			log.FinishedAt,
			log.DurationMS,
		)
		return err
	})
}

func (e *Engine) ListActionLogs(sessionID string, limit int) ([]ActionLog, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	rows, err := e.reader.Query(`
		SELECT id, session_id, action_type, target, status,
		       input_json, output_json, error_text,
		       started_at, finished_at, duration_ms
		FROM action_logs
		WHERE session_id IN (?, 'base')
		ORDER BY finished_at DESC, id DESC
		LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var logs []ActionLog
	for rows.Next() {
		var log ActionLog
		if err := rows.Scan(
			&log.ID,
			&log.SessionID,
			&log.ActionType,
			&log.Target,
			&log.Status,
			&log.InputJSON,
			&log.OutputJSON,
			&log.ErrorText,
			&log.StartedAt,
			&log.FinishedAt,
			&log.DurationMS,
		); err != nil {
			return nil, err
		}
		log = sanitizeActionLog(log)
		logs = append(logs, log)
	}
	return logs, rows.Err()
}

func (e *Engine) ListAudit(sessionID string, limit int) ([]AuditEvent, error) {
	sessionID, err := normalizeAndValidateWorkspaceID(sessionID)
	if err != nil {
		return nil, err
	}
	commits, err := e.recentCommits(sessionID, limit)
	if err != nil {
		return nil, err
	}
	actions, err := e.ListActionLogs(sessionID, limit)
	if err != nil {
		return nil, err
	}

	events := make([]AuditEvent, 0, len(commits)+len(actions))
	for _, commit := range commits {
		events = append(events, AuditEvent{
			Kind:      commit.Op,
			Timestamp: commit.Timestamp,
			Path:      commit.Path,
			CommitID:  commit.ID,
		})
	}
	for _, action := range actions {
		events = append(events, AuditEvent{
			Kind:       "action",
			Timestamp:  action.FinishedAt,
			ActionType: action.ActionType,
			Target:     action.Target,
			Status:     action.Status,
			DurationMS: action.DurationMS,
			ErrorText:  action.ErrorText,
		})
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].Timestamp == events[j].Timestamp {
			return events[i].Kind < events[j].Kind
		}
		return events[i].Timestamp > events[j].Timestamp
	})
	if len(events) > limit {
		events = events[:limit]
	}
	return events, nil
}

func sanitizeActionLog(log ActionLog) ActionLog {
	if log.ActionType != "http" {
		return log
	}
	rawTarget := log.Target
	sanitizedTarget := sanitizeAuditURL(rawTarget)
	log.Target = sanitizedTarget
	if rawTarget != "" && rawTarget != sanitizedTarget {
		log.ErrorText = strings.ReplaceAll(log.ErrorText, rawTarget, sanitizedTarget)
		log.InputJSON = strings.ReplaceAll(log.InputJSON, rawTarget, sanitizedTarget)
	}
	log.InputJSON = sanitizeHTTPInputJSON(log.InputJSON)
	return log
}

func sanitizeHTTPInputJSON(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return raw
	}
	if value, ok := payload["url"].(string); ok {
		payload["url"] = sanitizeAuditURL(value)
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return string(data)
}

func sanitizeAuditURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func (e *Engine) recentCommits(sessionID string, limit int) ([]Commit, error) {
	if err := e.beginRead(); err != nil {
		return nil, err
	}
	defer e.endRead()

	rows, err := e.reader.Query(`
		SELECT id, COALESCE(parent_id, ''), session_id, path, op, timestamp
		FROM commits
		WHERE session_id IN (?, 'base')
		ORDER BY timestamp DESC
		LIMIT ?`, sessionID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var commits []Commit
	for rows.Next() {
		var commit Commit
		if err := rows.Scan(&commit.ID, &commit.ParentID, &commit.SessionID, &commit.Path, &commit.Op, &commit.Timestamp); err != nil {
			return nil, err
		}
		commits = append(commits, commit)
	}
	return commits, rows.Err()
}
