package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shxms/slate/internal/action"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/subagent"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

const (
	maxFileBodyBytes = 8 << 20
	maxQueryLimit    = 500
	workspaceHeader  = "X-Slate-Workspace"
)

type Handler struct {
	vfs     *vfs.VFS
	engine  *state.Engine
	actions *action.Service
	cfg     config.Config
	logger  *slog.Logger
	mux     *http.ServeMux
	handler http.Handler
}

type restoreRequest struct {
	Commit string `json:"commit,omitempty"`
	Head   *int   `json:"head,omitempty"`
}

func New(v *vfs.VFS, e *state.Engine) *Handler {
	return NewWithConfig(v, e, config.DefaultConfig())
}

func NewWithConfig(v *vfs.VFS, e *state.Engine, cfg config.Config) *Handler {
	return NewWithDependencies(v, e, cfg, nil, nil)
}

func NewWithDependencies(v *vfs.VFS, e *state.Engine, cfg config.Config, actions *action.Service, logger *slog.Logger) *Handler {
	if actions == nil {
		actions = action.New(cfg, v, e)
	}
	if logger == nil {
		logger = slog.Default()
	}
	h := &Handler{
		vfs:     v,
		engine:  e,
		actions: actions,
		cfg:     cfg,
		logger:  logger,
		mux:     http.NewServeMux(),
	}
	h.registerRoutes()
	h.handler = h.withMiddleware(h.mux)
	return h
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.handler.ServeHTTP(w, r)
}

func (h *Handler) registerRoutes() {
	h.mux.HandleFunc("GET /_api/v1", h.handleDiscovery)
	h.mux.HandleFunc("GET /_api/v1/help", h.handleHelp)
	h.mux.HandleFunc("GET /_api/v1/health", h.handleHealth)
	h.mux.HandleFunc("GET /_api/v1/stats", h.handleStats)
	h.mux.HandleFunc("GET /_api/v1/audit", h.handleAudit)
	h.mux.HandleFunc("GET /_api/v1/actions/logs", h.handleActionLogs)
	h.mux.HandleFunc("GET /_api/v1/actions", h.handleActionDiscovery)

	h.mux.HandleFunc("POST /_api/v1/actions/exec", h.handleActionExec)
	h.mux.HandleFunc("POST /_api/v1/actions/http", h.handleActionHTTP)
	h.mux.HandleFunc("POST /_api/v1/actions/read", h.handleActionRead)
	h.mux.HandleFunc("POST /_api/v1/actions/write", h.handleActionWrite)

	h.mux.HandleFunc("GET /_api/v1/files/{path...}", h.handleFileGet)
	h.mux.HandleFunc("PUT /_api/v1/files/{path...}", h.handleFilePut)
	h.mux.HandleFunc("DELETE /_api/v1/files/{path...}", h.handleFileDelete)

	h.mux.HandleFunc("GET /_api/v1/stat/{path...}", h.handleStat)
	h.mux.HandleFunc("GET /_api/v1/ls/{path...}", h.handleList)
	h.mux.HandleFunc("GET /_api/v1/search", h.handleSearch)
	h.mux.HandleFunc("GET /_api/v1/search/{path...}", h.handleSearch)
	h.mux.HandleFunc("GET /_api/v1/watch/{path...}", h.handleWatch)

	h.mux.HandleFunc("GET /_api/v1/history/{path...}", h.handleHistory)
	h.mux.HandleFunc("GET /_api/v1/version/{path...}", h.handleVersion)
	h.mux.HandleFunc("GET /_api/v1/diff/{path...}", h.handleDiff)
	h.mux.HandleFunc("POST /_api/v1/restore/{path...}", h.handleRestore)
	h.mux.HandleFunc("GET /_api/v1/subagent/list", h.handleSubagentList)
	h.mux.HandleFunc("GET /_api/v1/subagent/status/{path...}", h.handleSubagentStatus)
}

func (h *Handler) withMiddleware(next http.Handler) http.Handler {
	return h.accessLogMiddleware(h.recoveryMiddleware(next))
}

func (h *Handler) recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				h.logger.Error("api panic", "method", r.Method, "path", r.URL.Path, "panic", rec)
				writeErrorPayload(w, http.StatusInternalServerError, "internal", "internal server error", nil)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) accessLogMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &responseRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		h.logger.Info("api request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"bytes", rec.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
		)
	})
}

func (h *Handler) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	writePrettyJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"version":     config.Version,
		"api_prefix":  "/_api/v1",
		"help_path":   "/_api/v1/help",
		"health_path": "/_api/v1/health",
		"workspace": map[string]any{
			"header":  workspaceHeader,
			"default": state.BaseWorkspaceID,
			"note":    "Use the Slate CLI first; API callers can override the default base workspace per request with X-Slate-Workspace",
		},
		"namespaces": map[string]any{
			"context": "/mem/...",
			"mounts":  "/mnt/<name>/...",
			"system":  "/sys/mounts/<name>/...",
		},
		"actions": map[string]any{
			"path":         "/_api/v1/actions",
			"description":  "Built-in action contracts and request or response fields",
			"exec_enabled": h.cfg.AllowExecActions,
			"http_enabled": h.cfg.AllowHTTPActions,
			"items":        actionContracts(),
		},
		"stats": map[string]any{
			"method":      http.MethodGet,
			"path":        "/_api/v1/stats",
			"description": "Workspace counters plus the latest visible commit and action metadata",
		},
		"files": map[string]any{
			"read": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/files/{path...}",
				"description": "Read a file from the Slate workspace",
			},
			"write": map[string]any{
				"method":      http.MethodPut,
				"path":        "/_api/v1/files/{path...}",
				"description": "Write a file into the Slate workspace",
			},
			"delete": map[string]any{
				"method":      http.MethodDelete,
				"path":        "/_api/v1/files/{path...}",
				"description": "Delete a file from the Slate workspace",
			},
			"list": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/ls/{path...}",
				"description": "List directory entries",
			},
			"search": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/search/{path...}",
				"description": "Search current workspace files under one path",
				"query": map[string]any{
					"q":     "required string search query",
					"limit": "optional integer, capped by query_limit_max",
				},
			},
			"watch": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/watch/{path...}",
				"description": "Block until one file changes or a timeout is reached",
				"query": map[string]any{
					"timeout_ms":   "optional integer timeout in milliseconds; default 30000; 0 waits indefinitely",
					"since_commit": "optional string last-seen commit id to avoid races between read and watch",
				},
			},
			"stat": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/stat/{path...}",
				"description": "Get file metadata including commit id",
			},
			"history": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/history/{path...}",
				"description": "Get commit history for one path",
				"query": map[string]any{
					"limit": "optional integer, capped by query_limit_max",
				},
			},
			"version": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/version/{path...}",
				"description": "Read a file at a specific commit id",
				"query": map[string]any{
					"commit": "required string commit id",
				},
			},
			"diff": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/diff/{path...}",
				"description": "Get a unified diff between two revisions of one file",
				"query": map[string]any{
					"from": "optional revision selector: commit id, CURRENT, CURRENT~N, HEAD, HEAD~N, or EMPTY",
					"to":   "optional revision selector: commit id, CURRENT, CURRENT~N, HEAD, HEAD~N, or EMPTY",
				},
			},
			"restore": map[string]any{
				"method":      http.MethodPost,
				"path":        "/_api/v1/restore/{path...}",
				"description": "Restore the current file from a previous version and write a new commit",
				"request": map[string]any{
					"one_of": []string{"commit", "head"},
					"fields": map[string]any{
						"commit": "string commit id to restore from",
						"head":   "integer history offset meaning HEAD~N where 0 means current HEAD",
					},
				},
			},
		},
		"audit": map[string]any{
			"combined": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/audit",
				"description": "Combined file and action audit events",
				"query": map[string]any{
					"limit": "optional integer, capped by query_limit_max",
				},
			},
			"actions": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/actions/logs",
				"description": "Action execution log with input and output summaries",
				"query": map[string]any{
					"limit": "optional integer, capped by query_limit_max",
				},
			},
		},
		"subagent": map[string]any{
			"list": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/subagent/list",
				"description": "List explicit delegated-agent status files across the visible workspace scope",
				"query": map[string]any{
					"root": "optional Slate root; default /mem/session expands to the canonical subagent status roots",
				},
			},
			"status": map[string]any{
				"method":      http.MethodGet,
				"path":        "/_api/v1/subagent/status/{path...}",
				"description": "Parse a delegated-agent progress file using the shared key:value status convention",
			},
		},
	})
}

func (h *Handler) handleHelp(w http.ResponseWriter, r *http.Request) {
	writeText(w, http.StatusOK, strings.TrimSpace(`
Slate API Index

Path forms:
- CLI and API paths use /mem/... for local context, /mnt/<name>/... for materialized API mounts, and /sys/mounts/<name>/... for mount state
- Mounted filesystem paths use ~/slate/... when optional WebDAV mount mode is enabled and succeeds

CLI first:
- prefer slate ls/read/write/search/stat/history/diff before reaching for HTTP
- use the API when your caller is HTTP-only or cannot execute the local CLI

Discovery:
- GET /_api/v1
- GET /_api/v1/help
- GET /_api/v1/actions
- GET /_api/v1/health
- GET /_api/v1/stats

Workspace selection:
- API callers can send X-Slate-Workspace: <name>
- if omitted, the request uses workspace "base"
- the WebDAV mount remains bound to the base workspace

Files:
- GET    /_api/v1/files/{path...}
- PUT    /_api/v1/files/{path...}
- DELETE /_api/v1/files/{path...}
- GET    /_api/v1/ls/{path...}
- GET    /_api/v1/search/{path...}?q=QUERY
- GET    /_api/v1/watch/{path...}?timeout_ms=30000
- GET    /_api/v1/stat/{path...}
- GET    /_api/v1/history/{path...}?limit=10
- GET    /_api/v1/version/{path...}?commit=COMMIT_ID
- GET    /_api/v1/diff/{path...}?from=CURRENT~1&to=CURRENT
- POST   /_api/v1/restore/{path...}

Actions:
- POST /_api/v1/actions/exec
- POST /_api/v1/actions/read
- POST /_api/v1/actions/write
- POST /_api/v1/actions/http

Notes:
- /_api/v1/files/* is the direct resource interface for normal file IO
- /_api/v1/actions/read and /_api/v1/actions/write are action-shaped equivalents for callers that only speak POST action invocations
- exec actions are disabled until allow_exec_actions=true
- outbound HTTP actions are disabled until allow_http_actions=true
- mount_status=failed is non-fatal when mount_required=false
- CURRENT means the effective file content for this workspace
- HEAD means the newest visible commit across this workspace and base

Stats:
- GET /_api/v1/stats

Stats notes:
- latest_commit includes the newest visible file write or delete with commit id, path, op, and timestamp
- latest_action includes the newest visible action log with action_type, target, status, and finished_at

Audit:
- GET /_api/v1/audit
- GET /_api/v1/actions/logs

Subagents:
- GET /_api/v1/subagent/list?root=/mem/session
- GET /_api/v1/subagent/status/{path...}

Subagent list scope:
- base workspace requests list explicit status files across all known workspaces
- non-base workspace requests list explicit status files only within that workspace

Example:
- curl -X PUT http://127.0.0.1:36587/_api/v1/files/mem/notes.md -d 'hello'
- curl http://127.0.0.1:36587/_api/v1/files/mem/notes.md
`)+"\n")
}

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":              "ok",
		"version":             config.Version,
		"actions":             []string{"exec", "http", "read", "write"},
		"exec_enabled":        h.cfg.AllowExecActions,
		"http_enabled":        h.cfg.AllowHTTPActions,
		"action_policy":       h.cfg.ActionPolicy,
		"history_depth_limit": vfs.HistoryDepthLimit(),
		"query_limit_max":     maxQueryLimit,
		"schema_version":      state.SchemaVersion(),
		"mount_enabled":       h.cfg.MountEnabled,
		"mount_required":      false,
		"workspace_root":      workspaceRoot(h.cfg),
		"slate_dir":           h.cfg.SlateDir,
		"db_path":             h.cfg.DBPath(),
		"config_path":         h.cfg.ConfigPath(),
		"pid":                 os.Getpid(),
		"workspace":           state.BaseWorkspaceID,
		"workspace_header":    workspaceHeader,
		"workspace_default":   state.BaseWorkspaceID,
		"api_prefix":          "/_api/v1",
		"discovery_path":      "/_api/v1",
	})
}

func workspaceRoot(cfg config.Config) string {
	if !cfg.MountEnabled {
		return ""
	}
	return cfg.MountPoint
}

func (h *Handler) handleStats(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	s, err := h.engine.GetStats(workspace.SessionID())
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	dbSizeBytes := int64(0)
	if info, err := os.Stat(h.cfg.DBPath()); err == nil {
		dbSizeBytes = info.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":        workspace.SessionID(),
		"file_count":       s.FileCount,
		"commit_count":     s.CommitCount,
		"action_count":     s.ActionCount,
		"latest_commit_at": s.LatestCommitAt,
		"latest_action_at": s.LatestActionAt,
		"latest_commit": map[string]any{
			"present":   s.LatestCommit.Present,
			"id":        s.LatestCommit.ID,
			"path":      s.LatestCommit.Path,
			"op":        s.LatestCommit.Op,
			"timestamp": s.LatestCommit.Timestamp,
		},
		"latest_action": map[string]any{
			"present":     s.LatestAction.Present,
			"action_type": s.LatestAction.ActionType,
			"target":      s.LatestAction.Target,
			"status":      s.LatestAction.Status,
			"finished_at": s.LatestAction.FinishedAt,
		},
		"db_size_bytes": dbSizeBytes,
	})
}

func (h *Handler) handleAudit(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	audit, err := h.engine.ListAudit(workspace.SessionID(), parseLimit(r, 50))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": workspace.SessionID(), "events": audit})
}

func (h *Handler) handleActionLogs(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	logs, err := h.engine.ListActionLogs(workspace.SessionID(), parseLimit(r, 50))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": workspace.SessionID(), "actions": logs})
}

func (h *Handler) handleActionDiscovery(w http.ResponseWriter, r *http.Request) {
	writePrettyJSON(w, http.StatusOK, map[string]any{
		"actions": actionContracts(),
	})
}

func (h *Handler) handleActionExec(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	var req action.ExecRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "exec"})
		return
	}
	result, err := h.actions.WithVFS(workspace).Exec(req)
	if err != nil {
		var execErr *action.ExecError
		if errors.As(err, &execErr) {
			writeJSON(w, http.StatusOK, execErr.Result)
			return
		}
		writeActionError(w, err, map[string]any{"action": "exec"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionHTTP(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	var req action.HTTPRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "http"})
		return
	}
	result, err := h.actions.WithVFS(workspace).HTTP(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "http", "target": req.URL})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionRead(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	var req action.ReadRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "read"})
		return
	}
	result, err := h.actions.WithVFS(workspace).Read(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "read", "path": req.Path})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionWrite(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	var req action.WriteRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "write"})
		return
	}
	result, err := h.actions.WithVFS(workspace).Write(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "write", "path": req.Path})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleFileGet(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	if pathState, err := workspace.PathState(path); err == nil {
		setPathStateHeaders(w, pathState)
	}
	data, err := workspace.Read(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (h *Handler) handleFilePut(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	data, err := io.ReadAll(io.LimitReader(r.Body, maxFileBodyBytes+1))
	if err != nil {
		writeErrorPayload(w, http.StatusBadRequest, "invalid_request", "failed to read request body", map[string]any{"path": path})
		return
	}
	if len(data) > maxFileBodyBytes {
		writeErrorPayload(w, http.StatusRequestEntityTooLarge, "body_too_large", "file body exceeds limit", map[string]any{
			"path":        path,
			"limit_bytes": maxFileBodyBytes,
		})
		return
	}
	if err := workspace.Write(path, data); err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	if err := workspace.Delete(path); err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleStat(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	meta, err := workspace.Stat(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	payload := map[string]any{
		"workspace": workspace.SessionID(),
		"path":      meta.Path,
		"size":      meta.Size,
		"mod_time":  meta.ModTime,
		"commit_id": meta.CommitID,
	}
	if pathState, err := workspace.PathState(path); err == nil {
		payload["path_state"] = pathState
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	entries, err := workspace.List(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	type entry struct {
		Name    string `json:"name"`
		IsDir   bool   `json:"is_dir"`
		Size    int64  `json:"size"`
		ModTime string `json:"mod_time,omitempty"`
	}
	out := make([]entry, len(entries))
	for i, e := range entries {
		out[i] = entry{Name: e.Name, IsDir: e.IsDir, Size: e.Size, ModTime: e.ModTime}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspace": workspace.SessionID(), "entries": out})
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/mem"
	if raw := r.PathValue("path"); raw != "" {
		path = "/" + raw
	}
	query := r.URL.Query().Get("q")
	if strings.TrimSpace(query) == "" {
		writeErrorPayload(w, http.StatusBadRequest, "missing_parameter", "missing q query parameter", map[string]any{
			"path":      path,
			"parameter": "q",
		})
		return
	}

	matches, err := workspace.Search(path, query, parseLimit(r, 50))
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace.SessionID(),
		"path":      path,
		"query":     query,
		"matches":   matches,
	})
}

func (h *Handler) handleWatch(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	timeout, err := parseTimeoutMS(r.URL.Query().Get("timeout_ms"), 30000)
	if err != nil {
		writeErrorPayload(w, http.StatusBadRequest, "invalid_request", err.Error(), map[string]any{"path": path})
		return
	}
	snapshot, timedOut, err := workspace.WaitForChange(r.Context(), path, r.URL.Query().Get("since_commit"), timeout)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":    workspace.SessionID(),
		"path":         path,
		"timed_out":    timedOut,
		"changed":      !timedOut,
		"since_commit": strings.TrimSpace(r.URL.Query().Get("since_commit")),
		"snapshot":     snapshot,
	})
}

func (h *Handler) handleHistory(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	if err := workspace.ValidateWorkspacePath(path); err != nil {
		writePathError(w, err, path)
		return
	}
	commits, err := h.engine.CommitLog(workspace.SessionID(), path, parseLimit(r, 20))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), map[string]any{"path": path})
		return
	}
	payload := map[string]any{"workspace": workspace.SessionID(), "commits": commits}
	if pathState, err := workspace.PathState(path); err == nil {
		payload["path_state"] = pathState
	}
	writeJSON(w, http.StatusOK, payload)
}

func (h *Handler) handleVersion(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	if err := workspace.ValidateWorkspacePath(path); err != nil {
		writePathError(w, err, path)
		return
	}
	commitID := r.URL.Query().Get("commit")
	if commitID == "" {
		writeErrorPayload(w, http.StatusBadRequest, "missing_parameter", "missing commit query parameter", map[string]any{
			"path":      path,
			"parameter": "commit",
		})
		return
	}
	data, err := h.engine.ReadAt(workspace.SessionID(), path, state.CommitID(commitID))
	if err != nil {
		writePathError(w, err, path)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (h *Handler) handleDiff(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	result, err := workspace.Diff(path, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace.SessionID(),
		"result":    result,
	})
}

func (h *Handler) handleRestore(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	if err := workspace.ValidateWorkspacePath(path); err != nil {
		writePathError(w, err, path)
		return
	}
	var req restoreRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"path": path, "action": "restore"})
		return
	}
	headProvided := req.Head != nil
	headValue := 0
	if req.Head != nil {
		headValue = *req.Head
	}
	if (req.Commit == "" && !headProvided) || (req.Commit != "" && headProvided) {
		writeErrorPayload(w, http.StatusBadRequest, "invalid_request", "provide exactly one of commit or head", map[string]any{
			"path": path,
		})
		return
	}
	if headProvided && headValue < 0 {
		writeErrorPayload(w, http.StatusBadRequest, "invalid_request", "head must be >= 0", map[string]any{
			"path": path,
			"head": headValue,
		})
		return
	}

	sourceCommit, err := resolveRestoreCommit(h.engine, workspace.SessionID(), path, req.Commit, headValue)
	if err != nil {
		writePathError(w, err, path)
		return
	}

	restoredCommit, bytes, err := h.engine.Restore(workspace.SessionID(), path, sourceCommit)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace":       workspace.SessionID(),
		"path":            path,
		"source_commit":   sourceCommit,
		"restored_commit": restoredCommit,
		"bytes":           bytes,
	})
}

func (h *Handler) handleSubagentList(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}

	root := r.URL.Query().Get("root")
	entries, err := subagent.CollectListEntries(h.engine, workspace, root)
	if err != nil {
		if errors.Is(err, state.ErrPathInvalid) {
			writeErrorPayload(w, http.StatusBadRequest, "invalid_path", err.Error(), map[string]any{
				"root": subagent.NormalizeListRoot(root),
			})
			return
		}
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), map[string]any{
			"root": subagent.NormalizeListRoot(root),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace.SessionID(),
		"root":      subagent.NormalizeListRoot(root),
		"roots":     subagent.ListRoots(root),
		"entries":   entries,
	})
}

func (h *Handler) handleSubagentStatus(w http.ResponseWriter, r *http.Request) {
	workspace, ok := h.requestWorkspace(w, r)
	if !ok {
		return
	}
	path := "/" + r.PathValue("path")
	data, err := workspace.Read(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"workspace": workspace.SessionID(),
		"status":    subagent.Parse(path, data),
	})
}

func parseLimit(r *http.Request, fallback int) int {
	limit := fallback
	if s := r.URL.Query().Get("limit"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > maxQueryLimit {
		return maxQueryLimit
	}
	return limit
}

func parseTimeoutMS(raw string, fallback int) (time.Duration, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Duration(fallback) * time.Millisecond, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("timeout_ms must be >= 0")
	}
	return time.Duration(n) * time.Millisecond, nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writePrettyJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeText(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

func (h *Handler) requestWorkspace(w http.ResponseWriter, r *http.Request) (*vfs.VFS, bool) {
	workspaceID := state.NormalizeWorkspaceID(r.Header.Get(workspaceHeader))
	if err := state.ValidateWorkspaceID(workspaceID); err != nil {
		writeErrorPayload(w, http.StatusBadRequest, "invalid_workspace", err.Error(), map[string]any{
			"workspace": workspaceID,
			"header":    workspaceHeader,
		})
		return nil, false
	}
	return h.vfs.WithSession(workspaceID), true
}

func writeActionError(w http.ResponseWriter, err error, details map[string]any) {
	switch {
	case errors.Is(err, action.ErrDenied):
		writeErrorPayload(w, http.StatusForbidden, "denied", err.Error(), details)
	case errors.Is(err, state.ErrPathInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_path", err.Error(), details)
	case errors.Is(err, state.ErrWorkspaceInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_workspace", err.Error(), details)
	case errors.Is(err, action.ErrInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_request", err.Error(), details)
	case errors.Is(err, state.ErrNotFound):
		writeErrorPayload(w, http.StatusNotFound, "not_found", "path does not exist", details)
	default:
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), details)
	}
}

func writePathError(w http.ResponseWriter, err error, path string) {
	details := map[string]any{"path": path}
	switch {
	case errors.Is(err, state.ErrNotFound):
		writeErrorPayload(w, http.StatusNotFound, "not_found", "path does not exist", details)
	case errors.Is(err, state.ErrPathInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_path", err.Error(), details)
	case errors.Is(err, state.ErrWorkspaceInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_workspace", err.Error(), details)
	default:
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), details)
	}
}

func writeErrorPayload(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	payload := map[string]any{
		"error":   code,
		"message": message,
	}
	for key, value := range details {
		payload[key] = value
	}
	writeJSON(w, status, payload)
}

func setPathStateHeaders(w http.ResponseWriter, pathState state.PathState) {
	w.Header().Set("X-Slate-Effective-Commit", pathState.Effective.Commit.ID)
	w.Header().Set("X-Slate-Effective-Workspace", pathState.Effective.Commit.SessionID)
	w.Header().Set("X-Slate-Latest-Visible-Commit", pathState.LatestVisible.Commit.ID)
	w.Header().Set("X-Slate-Latest-Visible-Workspace", pathState.LatestVisible.Commit.SessionID)
	if pathState.ShadowingNewerBase {
		w.Header().Set("X-Slate-Shadowing-Newer-Base", "true")
	}
}

type responseRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *responseRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *responseRecorder) Write(p []byte) (int, error) {
	n, err := r.ResponseWriter.Write(p)
	r.bytes += n
	return n, err
}

func actionContracts() map[string]any {
	return map[string]any{
		"exec": map[string]any{
			"method":      http.MethodPost,
			"path":        "/_api/v1/actions/exec",
			"description": "Run one local command without a shell when allow_exec_actions is enabled",
			"request": map[string]any{
				"required": []string{"command"},
				"optional": []string{"args", "cwd", "env", "timeout_ms"},
				"fields": map[string]any{
					"command":    "string executable name or path",
					"args":       "string[] command arguments",
					"cwd":        "string working directory",
					"env":        "object<string,string> extra environment variables",
					"timeout_ms": "integer command timeout in milliseconds",
				},
			},
			"response": map[string]any{
				"command":     "string[] executed command and args",
				"cwd":         "string working directory",
				"exit_code":   "integer process exit code",
				"stdout":      "string captured standard output",
				"stderr":      "string captured standard error",
				"duration_ms": "integer elapsed wall time in milliseconds",
				"timed_out":   "boolean set when timeout is reached",
				"truncated":   "boolean set when output exceeds capture limit",
				"error":       "string runtime or timeout error text",
			},
		},
		"http": map[string]any{
			"method":      http.MethodPost,
			"path":        "/_api/v1/actions/http",
			"description": "Make one outbound HTTP request when allow_http_actions is enabled",
			"request": map[string]any{
				"required": []string{"url"},
				"optional": []string{"method", "headers", "body", "timeout_ms"},
				"fields": map[string]any{
					"method":     "string HTTP method; default GET",
					"url":        "string http or https URL",
					"headers":    "object<string,string> request headers",
					"body":       "string request body",
					"timeout_ms": "integer request timeout in milliseconds",
				},
			},
			"response": map[string]any{
				"method":      "string effective HTTP method",
				"url":         "string request URL",
				"status_code": "integer HTTP status code",
				"headers":     "object<string,string> flattened response headers",
				"body":        "string response body",
				"duration_ms": "integer elapsed wall time in milliseconds",
				"truncated":   "boolean set when the body exceeds capture limit",
				"error":       "string request or transport error text",
			},
		},
		"read": map[string]any{
			"method":      http.MethodPost,
			"path":        "/_api/v1/actions/read",
			"description": "Read one path through the action API; equivalent to GET /_api/v1/files/{path...} for action-only callers",
			"request": map[string]any{
				"required": []string{"path"},
				"fields": map[string]any{
					"path": "string Slate path",
				},
			},
			"response": map[string]any{
				"path":    "string normalized Slate path",
				"content": "string file content",
				"size":    "integer content size in bytes",
			},
		},
		"write": map[string]any{
			"method":      http.MethodPost,
			"path":        "/_api/v1/actions/write",
			"description": "Write one path through the action API; equivalent to PUT /_api/v1/files/{path...} for action-only callers",
			"request": map[string]any{
				"required": []string{"path", "content"},
				"fields": map[string]any{
					"path":    "string Slate path",
					"content": "string file content to write",
				},
			},
			"response": map[string]any{
				"path":  "string normalized Slate path",
				"bytes": "integer content bytes written",
			},
		},
	}
}

func resolveRestoreCommit(engine *state.Engine, sessionID, path, commit string, head int) (state.CommitID, error) {
	if commit != "" {
		return state.CommitID(commit), nil
	}
	return engine.HeadMinusNForPath(sessionID, path, head)
}
