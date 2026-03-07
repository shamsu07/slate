package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/shxms/slate/internal/action"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

const (
	maxFileBodyBytes = 8 << 20
	maxQueryLimit    = 500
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

	h.mux.HandleFunc("GET /_api/v1/history/{path...}", h.handleHistory)
	h.mux.HandleFunc("GET /_api/v1/version/{path...}", h.handleVersion)
	h.mux.HandleFunc("POST /_api/v1/restore/{path...}", h.handleRestore)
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
		"actions": map[string]any{
			"path":        "/_api/v1/actions",
			"description": "Built-in action contracts and request or response fields",
			"items":       actionContracts(),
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
	})
}

func (h *Handler) handleHelp(w http.ResponseWriter, r *http.Request) {
	writeText(w, http.StatusOK, strings.TrimSpace(`
Slate API Index

Path forms:
- CLI and API paths use /mem/... (example: /mem/notes.md)
- Mounted filesystem paths use ~/slate/mem/... when WebDAV mount succeeds

Discovery:
- GET /_api/v1
- GET /_api/v1/help
- GET /_api/v1/actions
- GET /_api/v1/health

Files:
- GET    /_api/v1/files/{path...}
- PUT    /_api/v1/files/{path...}
- DELETE /_api/v1/files/{path...}
- GET    /_api/v1/ls/{path...}
- GET    /_api/v1/search/{path...}?q=QUERY
- GET    /_api/v1/stat/{path...}
- GET    /_api/v1/history/{path...}?limit=10
- GET    /_api/v1/version/{path...}?commit=COMMIT_ID
- POST   /_api/v1/restore/{path...}

Actions:
- POST /_api/v1/actions/exec
- POST /_api/v1/actions/read
- POST /_api/v1/actions/write
- POST /_api/v1/actions/http

Notes:
- /_api/v1/files/* is the direct resource interface for normal file IO
- /_api/v1/actions/read and /_api/v1/actions/write are action-shaped equivalents for callers that only speak POST action invocations
- mount_status=failed is non-fatal when mount_required=false

Audit:
- GET /_api/v1/audit
- GET /_api/v1/actions/logs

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
		"http_enabled":        h.cfg.AllowHTTPActions,
		"action_policy":       h.cfg.ActionPolicy,
		"history_depth_limit": vfs.HistoryDepthLimit(),
		"query_limit_max":     maxQueryLimit,
		"schema_version":      state.SchemaVersion(),
		"mount_required":      false,
		"workspace_root":      h.cfg.MountPoint,
		"slate_dir":           h.cfg.SlateDir,
		"db_path":             h.cfg.DBPath(),
		"config_path":         h.cfg.ConfigPath(),
		"pid":                 os.Getpid(),
		"session":             h.vfs.SessionID(),
		"api_prefix":          "/_api/v1",
		"discovery_path":      "/_api/v1",
	})
}

func (h *Handler) handleStats(w http.ResponseWriter, r *http.Request) {
	s, err := h.engine.GetStats(h.vfs.SessionID())
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	dbSizeBytes := int64(0)
	if info, err := os.Stat(h.cfg.DBPath()); err == nil {
		dbSizeBytes = info.Size()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"file_count":       s.FileCount,
		"commit_count":     s.CommitCount,
		"action_count":     s.ActionCount,
		"latest_commit_at": s.LatestCommitAt,
		"latest_action_at": s.LatestActionAt,
		"db_size_bytes":    dbSizeBytes,
	})
}

func (h *Handler) handleAudit(w http.ResponseWriter, r *http.Request) {
	audit, err := h.engine.ListAudit(h.vfs.SessionID(), parseLimit(r, 50))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": audit})
}

func (h *Handler) handleActionLogs(w http.ResponseWriter, r *http.Request) {
	logs, err := h.engine.ListActionLogs(h.vfs.SessionID(), parseLimit(r, 50))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"actions": logs})
}

func (h *Handler) handleActionDiscovery(w http.ResponseWriter, r *http.Request) {
	writePrettyJSON(w, http.StatusOK, map[string]any{
		"actions": actionContracts(),
	})
}

func (h *Handler) handleActionExec(w http.ResponseWriter, r *http.Request) {
	var req action.ExecRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "exec"})
		return
	}
	result, err := h.actions.Exec(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "exec"})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionHTTP(w http.ResponseWriter, r *http.Request) {
	var req action.HTTPRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "http"})
		return
	}
	result, err := h.actions.HTTP(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "http", "target": req.URL})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionRead(w http.ResponseWriter, r *http.Request) {
	var req action.ReadRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "read"})
		return
	}
	result, err := h.actions.Read(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "read", "path": req.Path})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleActionWrite(w http.ResponseWriter, r *http.Request) {
	var req action.WriteRequest
	if err := action.ReadJSON(r.Body, &req); err != nil {
		writeActionError(w, err, map[string]any{"action": "write"})
		return
	}
	result, err := h.actions.Write(req)
	if err != nil {
		writeActionError(w, err, map[string]any{"action": "write", "path": req.Path})
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) handleFileGet(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	data, err := h.vfs.Read(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (h *Handler) handleFilePut(w http.ResponseWriter, r *http.Request) {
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
	if err := h.vfs.Write(path, data); err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	if err := h.vfs.Delete(path); err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (h *Handler) handleStat(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	meta, err := h.vfs.Stat(path)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      meta.Path,
		"size":      meta.Size,
		"mod_time":  meta.ModTime,
		"commit_id": meta.CommitID,
	})
}

func (h *Handler) handleList(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	entries, err := h.vfs.List(path)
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
	writeJSON(w, http.StatusOK, map[string]any{"entries": out})
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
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

	matches, err := h.vfs.Search(path, query, parseLimit(r, 50))
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    path,
		"query":   query,
		"matches": matches,
	})
}

func (h *Handler) handleHistory(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	if err := h.vfs.ValidateWorkspacePath(path); err != nil {
		writePathError(w, err, path)
		return
	}
	commits, err := h.engine.CommitLog(h.vfs.SessionID(), path, parseLimit(r, 20))
	if err != nil {
		writeErrorPayload(w, http.StatusInternalServerError, "internal", err.Error(), map[string]any{"path": path})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"commits": commits})
}

func (h *Handler) handleVersion(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	if err := h.vfs.ValidateWorkspacePath(path); err != nil {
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
	data, err := h.engine.ReadAt(h.vfs.SessionID(), path, state.CommitID(commitID))
	if err != nil {
		writePathError(w, err, path)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	_, _ = w.Write(data)
}

func (h *Handler) handleRestore(w http.ResponseWriter, r *http.Request) {
	path := "/" + r.PathValue("path")
	if err := h.vfs.ValidateWorkspacePath(path); err != nil {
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

	sourceCommit, err := resolveRestoreCommit(h.engine, h.vfs.SessionID(), path, req.Commit, headValue)
	if err != nil {
		writePathError(w, err, path)
		return
	}

	restoredCommit, bytes, err := h.engine.Restore(h.vfs.SessionID(), path, sourceCommit)
	if err != nil {
		writePathError(w, err, path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":            path,
		"source_commit":   sourceCommit,
		"restored_commit": restoredCommit,
		"bytes":           bytes,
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

func writeActionError(w http.ResponseWriter, err error, details map[string]any) {
	switch {
	case errors.Is(err, action.ErrDenied):
		writeErrorPayload(w, http.StatusForbidden, "denied", err.Error(), details)
	case errors.Is(err, state.ErrPathInvalid):
		writeErrorPayload(w, http.StatusBadRequest, "invalid_path", err.Error(), details)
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
			"description": "Run one local command without a shell",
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
