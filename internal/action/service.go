package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/shxms/slate/internal/fileutil"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

const (
	defaultActionTimeout = 30 * time.Second
	maxActionBodyBytes   = 1 << 20
	maxActionOutputBytes = 1 << 20
	maxAuditJSONBytes    = 4096
)

var (
	ErrDenied  = errors.New("action denied")
	ErrInvalid = errors.New("invalid action request")
)

var deniedExecCommands = map[string]struct{}{
	"bash":       {},
	"cmd":        {},
	"cmd.exe":    {},
	"dash":       {},
	"doas":       {},
	"fish":       {},
	"powershell": {},
	"pwsh":       {},
	"sh":         {},
	"sudo":       {},
	"su":         {},
	"zsh":        {},
}

var inheritedEnvKeys = []string{
	"HOME",
	"LANG",
	"LC_ALL",
	"PATH",
	"PATHEXT",
	"SYSTEMROOT",
	"TEMP",
	"TMP",
	"TMPDIR",
	"USER",
}

type Service struct {
	cfg    config.Config
	vfs    *vfs.VFS
	engine *state.Engine
}

func New(cfg config.Config, v *vfs.VFS, e *state.Engine) *Service {
	return &Service{
		cfg:    cfg,
		vfs:    v,
		engine: e,
	}
}

func (s *Service) WithVFS(v *vfs.VFS) *Service {
	if s == nil {
		return nil
	}
	return &Service{
		cfg:    s.cfg,
		vfs:    v,
		engine: s.engine,
	}
}

type ExecRequest struct {
	Command   string            `json:"command"`
	Args      []string          `json:"args,omitempty"`
	Cwd       string            `json:"cwd,omitempty"`
	Env       map[string]string `json:"env,omitempty"`
	TimeoutMS int               `json:"timeout_ms,omitempty"`
}

type ExecResult struct {
	Command    []string `json:"command"`
	Cwd        string   `json:"cwd,omitempty"`
	ExitCode   int      `json:"exit_code"`
	Stdout     string   `json:"stdout"`
	Stderr     string   `json:"stderr"`
	DurationMS int64    `json:"duration_ms"`
	TimedOut   bool     `json:"timed_out,omitempty"`
	Truncated  bool     `json:"truncated,omitempty"`
	Error      string   `json:"error,omitempty"`
}

type ExecError struct {
	Result ExecResult
}

func (e *ExecError) Error() string {
	if e == nil {
		return ""
	}
	if e.Result.Error != "" {
		return e.Result.Error
	}
	if e.Result.ExitCode != 0 {
		return fmt.Sprintf("command exited with code %d", e.Result.ExitCode)
	}
	return "command execution failed"
}

type HTTPRequest struct {
	Method    string            `json:"method"`
	URL       string            `json:"url"`
	Headers   map[string]string `json:"headers,omitempty"`
	Body      string            `json:"body,omitempty"`
	TimeoutMS int               `json:"timeout_ms,omitempty"`
}

type HTTPResult struct {
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	DurationMS int64             `json:"duration_ms"`
	Truncated  bool              `json:"truncated,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type ReadRequest struct {
	Path string `json:"path"`
}

type ReadResult struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int    `json:"size"`
}

type WriteRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type WriteResult struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

func (s *Service) Exec(req ExecRequest) (ExecResult, error) {
	start := time.Now().UTC()
	inputSummary := map[string]any{
		"command":              req.Command,
		"args":                 req.Args,
		"cwd_requested":        req.Cwd,
		"env_keys":             sortedKeys(req.Env),
		"timeout_ms_requested": req.TimeoutMS,
	}

	if !s.cfg.AllowExecActions {
		err := fmt.Errorf("%w: exec actions are disabled; set allow_exec_actions to true to enable local command execution", ErrDenied)
		s.recordAction("exec", req.Command, "denied", inputSummary, nil, err.Error(), start, time.Now().UTC())
		return ExecResult{}, err
	}
	if err := validateExecRequest(req, s.cfg.ActionPolicy); err != nil {
		s.recordAction("exec", req.Command, statusForError(err), inputSummary, nil, err.Error(), start, time.Now().UTC())
		return ExecResult{}, err
	}

	effectiveCwd, err := effectiveExecCwd(req.Cwd)
	if err != nil {
		err = fmt.Errorf("%w: resolving cwd: %v", ErrInvalid, err)
		s.recordAction("exec", req.Command, statusForError(err), inputSummary, nil, err.Error(), start, time.Now().UTC())
		return ExecResult{}, err
	}
	inputSummary["cwd"] = effectiveCwd

	timeout := execTimeout(req.TimeoutMS, s.cfg.ActionPolicy)
	inputSummary["timeout_ms_effective"] = timeout.Milliseconds()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, req.Command, req.Args...)
	cmd.Dir = effectiveCwd
	cmd.Env = buildExecEnv(req.Env)

	stdout := &limitedBuffer{limit: maxActionOutputBytes}
	stderr := &limitedBuffer{limit: maxActionOutputBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	result := ExecResult{
		Command: append([]string{req.Command}, req.Args...),
		Cwd:     effectiveCwd,
	}

	runErr := cmd.Run()
	finished := time.Now().UTC()
	result.DurationMS = finished.Sub(start).Milliseconds()
	result.Stdout = stdout.String()
	result.Stderr = stderr.String()
	result.Truncated = stdout.truncated || stderr.truncated

	status := "ok"
	if ctx.Err() == context.DeadlineExceeded {
		result.TimedOut = true
		result.Error = ctx.Err().Error()
		status = "error"
	}

	if runErr != nil {
		var exitErr *exec.ExitError
		if errors.As(runErr, &exitErr) {
			result.ExitCode = exitErr.ExitCode()
			if result.Error == "" {
				status = "exit_nonzero"
			}
		} else {
			result.ExitCode = -1
			if result.Error == "" {
				result.Error = runErr.Error()
				status = "error"
			}
		}
	} else {
		result.ExitCode = 0
	}

	outputSummary := map[string]any{
		"exit_code":   result.ExitCode,
		"timed_out":   result.TimedOut,
		"duration_ms": result.DurationMS,
		"stdout":      truncateString(result.Stdout, maxAuditJSONBytes),
		"stderr":      truncateString(result.Stderr, maxAuditJSONBytes),
		"truncated":   result.Truncated,
	}
	if result.Error != "" {
		outputSummary["error"] = result.Error
	}
	logErr := s.recordAction("exec", req.Command, status, inputSummary, outputSummary, result.Error, start, finished)
	if logErr != nil {
		if result.Error == "" {
			result.Error = logErr.Error()
		}
		return result, logErr
	}

	if execErr := execFailure(result); execErr != nil {
		return result, execErr
	}
	return result, nil
}

func (s *Service) HTTP(req HTTPRequest) (HTTPResult, error) {
	start := time.Now().UTC()
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	inputSummary := map[string]any{
		"method":               method,
		"url":                  req.URL,
		"headers":              sanitizeHeaders(req.Headers),
		"body":                 truncateString(req.Body, maxAuditJSONBytes),
		"timeout_ms_requested": req.TimeoutMS,
	}

	if !s.cfg.AllowHTTPActions {
		err := fmt.Errorf("%w: HTTP actions are disabled; set allow_http_actions to true to enable outbound requests", ErrDenied)
		s.recordAction("http", req.URL, "denied", inputSummary, nil, err.Error(), start, time.Now().UTC())
		return HTTPResult{}, err
	}
	if err := validateHTTPRequest(req); err != nil {
		s.recordAction("http", req.URL, statusForError(err), inputSummary, nil, err.Error(), start, time.Now().UTC())
		return HTTPResult{}, err
	}

	timeout := httpTimeout(req.TimeoutMS, s.cfg.ActionPolicy)
	inputSummary["timeout_ms_effective"] = timeout.Milliseconds()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, method, req.URL, strings.NewReader(req.Body))
	if err != nil {
		s.recordAction("http", req.URL, "error", inputSummary, nil, err.Error(), start, time.Now().UTC())
		return HTTPResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(httpReq)
	result := HTTPResult{
		Method: method,
		URL:    req.URL,
	}
	finished := time.Now().UTC()
	result.DurationMS = finished.Sub(start).Milliseconds()
	status := "ok"

	if err != nil {
		result.Error = err.Error()
		status = "error"
		s.recordAction("http", req.URL, status, inputSummary, map[string]any{"error": result.Error, "duration_ms": result.DurationMS}, result.Error, start, finished)
		return result, nil
	}
	defer resp.Body.Close()

	body, truncated, readErr := readLimited(resp.Body, maxActionOutputBytes)
	if readErr != nil {
		result.Error = readErr.Error()
		status = "error"
	}
	result.StatusCode = resp.StatusCode
	result.Headers = flattenHeaders(resp.Header)
	result.Body = string(body)
	result.Truncated = truncated

	outputSummary := map[string]any{
		"status_code": result.StatusCode,
		"headers":     sanitizeHeaders(result.Headers),
		"body":        truncateString(result.Body, maxAuditJSONBytes),
		"duration_ms": result.DurationMS,
		"truncated":   result.Truncated,
	}
	if result.Error != "" {
		outputSummary["error"] = result.Error
	}
	logErr := s.recordAction("http", req.URL, status, inputSummary, outputSummary, result.Error, start, finished)
	if logErr != nil && result.Error == "" {
		result.Error = logErr.Error()
	}

	return result, nil
}

func (s *Service) Read(req ReadRequest) (ReadResult, error) {
	start := time.Now().UTC()
	path := normalizeActionPath(req.Path)
	if path == "/" {
		err := fmt.Errorf("%w: missing path", ErrInvalid)
		s.recordAction("read", path, "error", map[string]any{"path": path}, nil, err.Error(), start, time.Now().UTC())
		return ReadResult{}, err
	}
	inputSummary := map[string]any{"path": path}
	data, err := s.vfs.Read(path)
	finished := time.Now().UTC()
	if err != nil {
		s.recordAction("read", path, statusForPathError(err), inputSummary, nil, err.Error(), start, finished)
		return ReadResult{}, err
	}

	result := ReadResult{Path: path, Content: string(data), Size: len(data)}
	outputSummary := map[string]any{"size": result.Size, "content": truncateString(result.Content, maxAuditJSONBytes)}
	logErr := s.recordAction("read", path, "ok", inputSummary, outputSummary, "", start, finished)
	if logErr != nil {
		return result, nil
	}
	return result, nil
}

func (s *Service) Write(req WriteRequest) (WriteResult, error) {
	start := time.Now().UTC()
	path := normalizeActionPath(req.Path)
	if path == "/" {
		err := fmt.Errorf("%w: missing path", ErrInvalid)
		s.recordAction("write", path, "error", map[string]any{"path": path}, nil, err.Error(), start, time.Now().UTC())
		return WriteResult{}, err
	}
	inputSummary := map[string]any{"path": path, "content": truncateString(req.Content, maxAuditJSONBytes)}
	if err := s.vfs.Write(path, []byte(req.Content)); err != nil {
		finished := time.Now().UTC()
		s.recordAction("write", path, statusForPathError(err), inputSummary, nil, err.Error(), start, finished)
		return WriteResult{}, err
	}
	finished := time.Now().UTC()
	result := WriteResult{Path: path, Bytes: len(req.Content)}
	outputSummary := map[string]any{"bytes": result.Bytes}
	logErr := s.recordAction("write", path, "ok", inputSummary, outputSummary, "", start, finished)
	if logErr != nil {
		return result, nil
	}
	return result, nil
}

func ReadJSON(r io.Reader, dst any) error {
	data, err := io.ReadAll(io.LimitReader(r, maxActionBodyBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxActionBodyBytes {
		return fmt.Errorf("%w: request body exceeds %d bytes", ErrInvalid, maxActionBodyBytes)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return fmt.Errorf("%w: missing JSON body", ErrInvalid)
	}
	if err := fileutil.DecodeJSONStrict(data, dst); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return nil
}

func validateExecRequest(req ExecRequest, policy config.ActionPolicy) error {
	if req.Command == "" {
		return fmt.Errorf("%w: missing command", ErrInvalid)
	}
	if containsControl(req.Command) {
		return fmt.Errorf("%w: invalid command", ErrInvalid)
	}
	identity := resolveExecCommandIdentity(req.Command)
	if commandDenied(identity) {
		return fmt.Errorf("%w: command %q is not allowed", ErrDenied, filepath.Base(req.Command))
	}
	if !commandAllowed(identity, policy.AllowedExecCommands) {
		return fmt.Errorf("%w: command %q is not in allowed_exec_commands policy", ErrDenied, req.Command)
	}
	for _, arg := range req.Args {
		if containsControl(arg) {
			return fmt.Errorf("%w: invalid argument", ErrInvalid)
		}
	}
	if req.Cwd != "" {
		if containsControl(req.Cwd) {
			return fmt.Errorf("%w: invalid cwd", ErrInvalid)
		}
		info, err := os.Stat(req.Cwd)
		if err != nil {
			return fmt.Errorf("%w: cwd: %v", ErrInvalid, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("%w: cwd must be a directory", ErrInvalid)
		}
	}
	if err := validateExecCwd(req.Cwd, policy.AllowedExecRoots); err != nil {
		return err
	}
	return nil
}

func validateHTTPRequest(req HTTPRequest) error {
	if req.URL == "" {
		return fmt.Errorf("%w: missing url", ErrInvalid)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		return fmt.Errorf("%w: invalid url: %v", ErrInvalid, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: only http and https URLs are supported", ErrInvalid)
	}
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	switch method {
	case http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodPatch, http.MethodPost, http.MethodPut:
		return nil
	default:
		return fmt.Errorf("%w: unsupported method %q", ErrInvalid, method)
	}
}

func (s *Service) recordAction(kind, target, status string, input, output any, errText string, startedAt, finishedAt time.Time) error {
	return s.engine.RecordAction(state.ActionLog{
		SessionID:  s.vfs.SessionID(),
		ActionType: kind,
		Target:     target,
		Status:     status,
		InputJSON:  marshalAuditJSON(input),
		OutputJSON: marshalAuditJSON(output),
		ErrorText:  truncateString(errText, maxAuditJSONBytes),
		StartedAt:  startedAt.Format(time.RFC3339Nano),
		FinishedAt: finishedAt.Format(time.RFC3339Nano),
		DurationMS: finishedAt.Sub(startedAt).Milliseconds(),
	})
}

func buildExecEnv(extra map[string]string) []string {
	env := make([]string, 0, len(inheritedEnvKeys)+len(extra)+1)
	seen := make(map[string]bool, len(inheritedEnvKeys)+len(extra))
	for _, key := range inheritedEnvKeys {
		if value, ok := os.LookupEnv(key); ok {
			env = append(env, key+"="+value)
			seen[key] = true
		}
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0")
	seen["GIT_TERMINAL_PROMPT"] = true
	for key, value := range extra {
		if key == "" || containsControl(key) || containsControl(value) {
			continue
		}
		entry := key + "=" + value
		if seen[key] {
			for i := range env {
				if strings.HasPrefix(env[i], key+"=") {
					env[i] = entry
					break
				}
			}
			continue
		}
		env = append(env, entry)
		seen[key] = true
	}
	return env
}

func normalizedTimeout(timeoutMS int) time.Duration {
	if timeoutMS <= 0 {
		return defaultActionTimeout
	}
	if timeoutMS > int((5 * time.Minute).Milliseconds()) {
		return 5 * time.Minute
	}
	return time.Duration(timeoutMS) * time.Millisecond
}

func execTimeout(timeoutMS int, policy config.ActionPolicy) time.Duration {
	return applyTimeoutCeiling(normalizedTimeout(timeoutMS), policy.MaxExecTimeoutMS)
}

func httpTimeout(timeoutMS int, policy config.ActionPolicy) time.Duration {
	return applyTimeoutCeiling(normalizedTimeout(timeoutMS), policy.MaxHTTPTimeoutMS)
}

func applyTimeoutCeiling(base time.Duration, ceilingMS int) time.Duration {
	if ceilingMS <= 0 {
		return base
	}
	ceiling := time.Duration(ceilingMS) * time.Millisecond
	if ceiling < time.Millisecond {
		return time.Millisecond
	}
	if base > ceiling {
		return ceiling
	}
	return base
}

func readLimited(r io.Reader, limit int64) ([]byte, bool, error) {
	lr := &io.LimitedReader{R: r, N: limit + 1}
	data, err := io.ReadAll(lr)
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return data[:limit], true, nil
	}
	return data, false, nil
}

func flattenHeaders(headers http.Header) map[string]string {
	flat := make(map[string]string, len(headers))
	for key, values := range headers {
		flat[key] = strings.Join(values, ", ")
	}
	return flat
}

func sanitizeHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	sanitized := make(map[string]string, len(headers))
	for key, value := range headers {
		if isSensitiveKey(key) {
			sanitized[key] = "[redacted]"
			continue
		}
		sanitized[key] = truncateString(value, maxAuditJSONBytes)
	}
	return sanitized
}

func isSensitiveKey(key string) bool {
	key = strings.ToLower(strings.TrimSpace(key))
	return strings.Contains(key, "authorization") || strings.Contains(key, "cookie") || strings.Contains(key, "token") || strings.Contains(key, "secret")
}

func marshalAuditJSON(v any) string {
	if v == nil {
		return ""
	}
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	if len(data) > maxAuditJSONBytes {
		truncated, err := json.Marshal(map[string]any{
			"truncated": true,
			"preview":   truncateString(string(data), maxAuditJSONBytes/2),
			"size":      len(data),
		})
		if err != nil {
			return ""
		}
		return string(truncated)
	}
	return string(data)
}

func truncateString(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "...[truncated]"
}

func normalizeActionPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	if !strings.HasPrefix(path, "/") {
		return "/" + path
	}
	return path
}

func containsControl(s string) bool {
	return strings.ContainsAny(s, "\x00\r\n")
}

func sortedKeys(m map[string]string) []string {
	if len(m) == 0 {
		return nil
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type execCommandIdentity struct {
	raw      string
	resolved string
	found    bool
}

func resolveExecCommandIdentity(command string) execCommandIdentity {
	identity := execCommandIdentity{raw: command}
	var path string
	switch {
	case isPathLikeCommand(command):
		resolved, err := canonicalPath(command)
		if err == nil {
			path = resolved
		}
	default:
		lookedUp, err := exec.LookPath(command)
		if err == nil {
			resolved, err := canonicalPath(lookedUp)
			if err == nil {
				path = resolved
			} else {
				path = lookedUp
			}
		}
	}
	if path != "" {
		identity.resolved = path
		identity.found = true
	}
	return identity
}

func commandDenied(identity execCommandIdentity) bool {
	candidates := []string{filepath.Base(identity.raw)}
	if identity.found {
		candidates = append(candidates, filepath.Base(identity.resolved))
	}
	for _, candidate := range candidates {
		if _, denied := deniedExecCommands[strings.ToLower(candidate)]; denied {
			return true
		}
	}
	return false
}

func commandAllowed(command execCommandIdentity, allowed []string) bool {
	if len(allowed) == 0 {
		return true
	}
	for _, item := range allowed {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		allowedIdentity := resolveExecCommandIdentity(item)
		if command.found && allowedIdentity.found && equalExecutablePaths(command.resolved, allowedIdentity.resolved) {
			return true
		}
		if strings.EqualFold(item, command.raw) {
			return true
		}
	}
	return false
}

func execFailure(result ExecResult) error {
	if result.TimedOut || result.ExitCode != 0 || result.Error != "" {
		return &ExecError{Result: result}
	}
	return nil
}

func equalExecutablePaths(a, b string) bool {
	a = filepath.Clean(a)
	b = filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

func isPathLikeCommand(command string) bool {
	if filepath.IsAbs(command) || filepath.VolumeName(command) != "" {
		return true
	}
	return strings.ContainsAny(command, `/\`)
}

func effectiveExecCwd(cwd string) (string, error) {
	if strings.TrimSpace(cwd) == "" {
		return canonicalPath(".")
	}
	return canonicalPath(cwd)
}

func validateExecCwd(cwd string, roots []string) error {
	if len(roots) == 0 {
		return nil
	}
	if strings.TrimSpace(cwd) == "" {
		return fmt.Errorf("%w: cwd is required when allowed_exec_roots is configured", ErrDenied)
	}
	normalizedCwd, err := canonicalPath(cwd)
	if err != nil {
		return fmt.Errorf("%w: cwd: %v", ErrInvalid, err)
	}
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		normalizedRoot, err := canonicalPath(root)
		if err != nil {
			continue
		}
		if withinRoot(normalizedCwd, normalizedRoot) {
			return nil
		}
	}
	return fmt.Errorf("%w: cwd %q is outside allowed_exec_roots policy", ErrDenied, cwd)
}

func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err == nil {
		return resolved, nil
	}
	if os.IsNotExist(err) {
		return filepath.Clean(abs), nil
	}
	return "", err
}

func withinRoot(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func statusForError(err error) string {
	if errors.Is(err, ErrDenied) {
		return "denied"
	}
	return "error"
}

func statusForPathError(err error) string {
	if errors.Is(err, state.ErrNotFound) {
		return "not_found"
	}
	if errors.Is(err, state.ErrPathInvalid) {
		return "invalid_path"
	}
	return "error"
}

type limitedBuffer struct {
	limit     int
	truncated bool
	buf       bytes.Buffer
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	written := len(p)
	remaining := b.limit - b.buf.Len()
	if remaining <= 0 {
		b.truncated = true
		return written, nil
	}
	if len(p) > remaining {
		b.truncated = true
		p = p[:remaining]
	}
	_, err := b.buf.Write(p)
	return written, err
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}
