package mountapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shxms/slate/internal/action"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
)

type NodeRecord struct {
	Mount         string   `json:"mount"`
	Path          string   `json:"path"`
	Kind          string   `json:"kind"`
	SnapshotID    string   `json:"snapshot_id"`
	RemoteURL     string   `json:"remote_url"`
	RemotePath    string   `json:"remote_path"`
	Method        string   `json:"method"`
	StatusCode    int      `json:"status_code"`
	RemoteVersion string   `json:"remote_version,omitempty"`
	ETag          string   `json:"etag,omitempty"`
	LastModified  string   `json:"last_modified,omitempty"`
	FetchedAt     string   `json:"fetched_at"`
	ExpiresAt     string   `json:"expires_at"`
	Stale         bool     `json:"stale"`
	Partial       bool     `json:"partial,omitempty"`
	Capabilities  []string `json:"capabilities,omitempty"`
}

type MountHealth struct {
	Name           string `json:"name"`
	Kind           string `json:"kind"`
	BaseURL        string `json:"base_url"`
	AuthProfile    string `json:"auth_profile,omitempty"`
	AuthReady      bool   `json:"auth_ready"`
	AuthError      string `json:"auth_error,omitempty"`
	Resources      int    `json:"resources"`
	Collections    int    `json:"collections"`
	Queries        int    `json:"queries"`
	Actions        int    `json:"actions"`
	LastCheckedAt  string `json:"last_checked_at"`
	LastError      string `json:"last_error,omitempty"`
	LastSuccessAt  string `json:"last_success_at,omitempty"`
	CapabilityMode string `json:"capability_mode"`
}

type JobStatus struct {
	State      string `json:"state"`
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	DurationMS int64  `json:"duration_ms"`
	StatusCode int    `json:"status_code,omitempty"`
	Error      string `json:"error,omitempty"`
}

type JobResult struct {
	Method     string            `json:"method"`
	URL        string            `json:"url"`
	StatusCode int               `json:"status_code"`
	Headers    map[string]string `json:"headers,omitempty"`
	Body       string            `json:"body,omitempty"`
	DurationMS int64             `json:"duration_ms"`
	Truncated  bool              `json:"truncated,omitempty"`
	Error      string            `json:"error,omitempty"`
}

type requestContext struct {
	baseURL string
	params  map[string]string
	auth    *resolvedHeader
}

func (r *Registry) ListMounted(sessionID, relPath string) ([]state.DirEntry, error) {
	mountName, mountRel, mount, err := r.resolveMount(relPath)
	if err != nil {
		return nil, err
	}
	if mount == nil {
		names := r.MountNames()
		entries := make([]state.DirEntry, 0, len(names))
		for _, name := range names {
			entries = append(entries, state.DirEntry{Name: name, IsDir: true})
		}
		return entries, nil
	}
	mountRel = cleanRelPath(mountRel)
	if opPath, ok := mount.matchOperationPath(mountRel); ok {
		return r.listOperationPath(sessionID, mountName, mount, opPath)
	}

	if collection, params, ok := mount.matchCollection(mountRel); ok {
		if err := r.ensureCollectionSnapshot(sessionID, mountName, mount, collection, params); err != nil {
			return nil, err
		}
	}
	if resource, params, ok := mount.matchResource(mountRel); ok {
		if err := r.ensureResourceSnapshot(sessionID, mountName, mount, resource, params); err != nil {
			return nil, err
		}
	}

	entries := make(map[string]state.DirEntry)
	for _, entry := range r.virtualEntriesForDir(sessionID, mountName, mount, mountRel) {
		entries[entry.Name] = entry
	}
	for _, entry := range r.engineEntries(sessionID, mountedDirPath(mountName, mountRel)) {
		entries[entry.Name] = entry
	}
	if len(entries) == 0 {
		if mountRel == "" {
			return nil, nil
		}
		return nil, state.ErrNotFound
	}
	return sortedEntries(entries), nil
}

func (r *Registry) ReadMounted(sessionID, relPath string) ([]byte, error) {
	mountName, mountRel, mount, err := r.resolveMount(relPath)
	if err != nil {
		return nil, err
	}
	if mount == nil {
		return nil, state.ErrNotFound
	}
	mountRel = cleanRelPath(mountRel)
	if opPath, ok := mount.matchOperationPath(mountRel); ok {
		return r.readOperationPath(sessionID, mountName, mount, opPath)
	}

	parent, fileName := splitParentFile(mountRel)
	switch fileName {
	case "_meta.yaml", "data.json", "summary.md":
		if collection, params, ok := mount.matchCollection(parent); ok {
			if err := r.ensureCollectionSnapshot(sessionID, mountName, mount, collection, params); err != nil {
				return nil, err
			}
			return r.engine.Read(sessionID, mountedFilePath(mountName, mountRel))
		}
		if resource, params, ok := mount.matchResource(parent); ok {
			if err := r.ensureResourceSnapshot(sessionID, mountName, mount, resource, params); err != nil {
				return nil, err
			}
			return r.engine.Read(sessionID, mountedFilePath(mountName, mountRel))
		}
	}
	return r.engine.Read(sessionID, mountedFilePath(mountName, mountRel))
}

func (r *Registry) StatMounted(sessionID, relPath string) (*state.FileMeta, error) {
	mountName, mountRel, mount, err := r.resolveMount(relPath)
	if err != nil {
		return nil, err
	}
	if mount == nil {
		return &state.FileMeta{Path: "/mnt", Size: 0}, nil
	}
	mountRel = cleanRelPath(mountRel)
	if mountRel == "" {
		return &state.FileMeta{Path: mountedDirPath(mountName, ""), Size: 0}, nil
	}
	if opPath, ok := mount.matchOperationPath(mountRel); ok {
		return r.statOperationPath(sessionID, mountName, mount, opPath)
	}

	if _, params, ok := mount.matchCollection(mountRel); ok {
		_ = params
		return &state.FileMeta{Path: mountedDirPath(mountName, mountRel), Size: 0}, nil
	}
	if _, params, ok := mount.matchResource(mountRel); ok {
		_ = params
		return &state.FileMeta{Path: mountedDirPath(mountName, mountRel), Size: 0}, nil
	}

	parent, fileName := splitParentFile(mountRel)
	switch fileName {
	case "_meta.yaml", "data.json", "summary.md":
		if collection, params, ok := mount.matchCollection(parent); ok {
			if err := r.ensureCollectionSnapshot(sessionID, mountName, mount, collection, params); err != nil {
				return nil, err
			}
			return r.engine.Stat(sessionID, mountedFilePath(mountName, mountRel))
		}
		if resource, params, ok := mount.matchResource(parent); ok {
			if err := r.ensureResourceSnapshot(sessionID, mountName, mount, resource, params); err != nil {
				return nil, err
			}
			return r.engine.Stat(sessionID, mountedFilePath(mountName, mountRel))
		}
	}

	if meta, err := r.engine.Stat(sessionID, mountedFilePath(mountName, mountRel)); err == nil {
		return meta, nil
	}
	if entries, err := r.ListMounted(sessionID, relPath); err == nil && len(entries) > 0 {
		return &state.FileMeta{Path: mountedDirPath(mountName, mountRel), Size: 0}, nil
	}
	return nil, state.ErrNotFound
}

func (r *Registry) WriteMounted(sessionID, relPath string, data []byte) error {
	mountName, mountRel, mount, err := r.resolveMount(relPath)
	if err != nil {
		return err
	}
	if mount == nil {
		return fmt.Errorf("%w: writes require a specific mount path", state.ErrPathInvalid)
	}
	opPath, ok := mount.matchOperationPath(mountRel)
	if !ok || opPath.JobID == "" || opPath.FileName != "input.json" {
		return fmt.Errorf("%w: mounted API paths are read-only except for .actions/.queries job input.json files", state.ErrPathInvalid)
	}
	if _, err := r.engine.Stat(sessionID, mountedFilePath(mountName, mountRel)); err == nil {
		return fmt.Errorf("%w: job input already exists", state.ErrPathInvalid)
	}
	if !errors.Is(err, state.ErrNotFound) && err != nil {
		return err
	}
	if _, err := r.engine.Write(sessionID, mountedFilePath(mountName, mountRel), data); err != nil {
		return err
	}
	return r.executeJob(sessionID, mountName, mount, opPath, data)
}

func (r *Registry) DeleteMounted(sessionID, relPath string) error {
	return fmt.Errorf("%w: mounted API paths are read-only", state.ErrPathInvalid)
}

func (r *Registry) ListSystem(sessionID, relPath string) ([]state.DirEntry, error) {
	_ = sessionID
	relPath = cleanRelPath(relPath)
	switch relPath {
	case "":
		return []state.DirEntry{{Name: "mounts", IsDir: true}}, nil
	case "mounts":
		names := r.MountNames()
		entries := make([]state.DirEntry, 0, len(names))
		for _, name := range names {
			entries = append(entries, state.DirEntry{Name: name, IsDir: true})
		}
		return entries, nil
	}

	parts := splitRelPath(relPath)
	if len(parts) < 2 || parts[0] != "mounts" {
		return nil, state.ErrNotFound
	}
	mount, ok := r.Mount(parts[1])
	if !ok {
		return nil, state.ErrNotFound
	}
	if len(parts) == 2 {
		if err := r.materializeMountSystemFiles(parts[1], mount, ""); err != nil {
			return nil, err
		}
		entries := []state.DirEntry{
			{Name: "manifest.json", IsDir: false},
			{Name: "health.json", IsDir: false},
			{Name: "summary.md", IsDir: false},
			{Name: "nodes", IsDir: true},
		}
		return entries, nil
	}
	if len(parts) == 3 && parts[2] == "nodes" {
		entries, err := r.engine.List(state.BaseWorkspaceID, sysMountPath(parts[1], "nodes"))
		if errors.Is(err, state.ErrNotFound) {
			return nil, nil
		}
		return entries, err
	}
	return r.engine.List(state.BaseWorkspaceID, sysMountPath(parts[1], strings.Join(parts[2:], "/")))
}

func (r *Registry) ReadSystem(sessionID, relPath string) ([]byte, error) {
	_ = sessionID
	relPath = cleanRelPath(relPath)
	parts := splitRelPath(relPath)
	if len(parts) < 3 || parts[0] != "mounts" {
		return nil, state.ErrNotFound
	}
	mount, ok := r.Mount(parts[1])
	if !ok {
		return nil, state.ErrNotFound
	}
	if err := r.materializeMountSystemFiles(parts[1], mount, ""); err != nil {
		return nil, err
	}
	return r.engine.Read(state.BaseWorkspaceID, sysMountPath(parts[1], strings.Join(parts[2:], "/")))
}

func (r *Registry) StatSystem(sessionID, relPath string) (*state.FileMeta, error) {
	_ = sessionID
	relPath = cleanRelPath(relPath)
	switch relPath {
	case "":
		return &state.FileMeta{Path: "/sys", Size: 0}, nil
	case "mounts":
		return &state.FileMeta{Path: "/sys/mounts", Size: 0}, nil
	}
	parts := splitRelPath(relPath)
	if len(parts) >= 2 && parts[0] == "mounts" {
		if len(parts) == 2 {
			return &state.FileMeta{Path: sysMountPath(parts[1], ""), Size: 0}, nil
		}
		if meta, err := r.engine.Stat(state.BaseWorkspaceID, sysMountPath(parts[1], strings.Join(parts[2:], "/"))); err == nil {
			return meta, nil
		}
		if entries, err := r.ListSystem(sessionID, relPath); err == nil && len(entries) > 0 {
			return &state.FileMeta{Path: sysMountPath(parts[1], strings.Join(parts[2:], "/")), Size: 0}, nil
		}
	}
	return nil, state.ErrNotFound
}

func (r *Registry) resolveMount(relPath string) (string, string, *compiledMount, error) {
	relPath = cleanRelPath(relPath)
	if relPath == "" {
		return "", "", nil, nil
	}
	parts := splitRelPath(relPath)
	if len(parts) == 0 {
		return "", "", nil, nil
	}
	mountName := parts[0]
	mount, ok := r.Mount(mountName)
	if !ok {
		return "", "", nil, state.ErrNotFound
	}
	return mountName, strings.Join(parts[1:], "/"), mount, nil
}

func (m *compiledMount) matchCollection(rel string) (*compiledCollection, map[string]string, bool) {
	for i := range m.Collections {
		params, ok := m.Collections[i].Path.Match(rel)
		if ok {
			return &m.Collections[i], params, true
		}
	}
	return nil, nil, false
}

func (m *compiledMount) matchResource(rel string) (*compiledResource, map[string]string, bool) {
	for i := range m.Resources {
		params, ok := m.Resources[i].Path.Match(rel)
		if ok {
			return &m.Resources[i], params, true
		}
	}
	return nil, nil, false
}

func (m *compiledMount) operationsForTarget(kind, relDir string) []compiledJobOperation {
	var source []compiledJobOperation
	if kind == "actions" {
		source = m.Actions
	} else {
		source = m.Queries
	}
	var ops []compiledJobOperation
	for _, op := range source {
		if _, ok := op.TargetDir.Match(relDir); ok {
			ops = append(ops, op)
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].Def.Name < ops[j].Def.Name })
	return ops
}

type operationPath struct {
	Kind       string
	TargetDir  string
	Operation  *compiledJobOperation
	PathParams map[string]string
	JobID      string
	FileName   string
	State      string
}

func (m *compiledMount) matchOperationPath(rel string) (operationPath, bool) {
	parts := splitRelPath(rel)
	for i, part := range parts {
		if part != ".actions" && part != ".queries" {
			continue
		}
		if i+1 >= len(parts) {
			return operationPath{Kind: strings.TrimPrefix(part, "."), TargetDir: strings.Join(parts[:i], "/"), State: "kind-root"}, true
		}
		kind := strings.TrimPrefix(part, ".")
		targetDir := strings.Join(parts[:i], "/")
		name := parts[i+1]
		var candidates []compiledJobOperation
		if kind == "actions" {
			candidates = m.Actions
		} else {
			candidates = m.Queries
		}
		for idx := range candidates {
			op := candidates[idx]
			params, ok := op.TargetDir.Match(targetDir)
			if !ok || op.Def.Name != name {
				continue
			}
			path := operationPath{
				Kind:       kind,
				TargetDir:  targetDir,
				Operation:  &op,
				PathParams: params,
				State:      "op-root",
			}
			rest := parts[i+2:]
			switch len(rest) {
			case 0:
				return path, true
			case 1:
				switch rest[0] {
				case "README.md":
					path.FileName = "README.md"
					path.State = "doc"
					return path, true
				case "input.schema.json":
					path.FileName = "input.schema.json"
					path.State = "doc"
					return path, true
				case "jobs":
					path.State = "jobs-root"
					return path, true
				}
			case 2:
				if rest[0] == "jobs" {
					path.JobID = rest[1]
					path.State = "job-root"
					return path, true
				}
			case 3:
				if rest[0] == "jobs" {
					path.JobID = rest[1]
					path.FileName = rest[2]
					path.State = "job-file"
					return path, true
				}
			}
		}
	}
	return operationPath{}, false
}

func (r *Registry) listOperationPath(sessionID, mountName string, mount *compiledMount, opPath operationPath) ([]state.DirEntry, error) {
	switch opPath.State {
	case "kind-root":
		ops := mount.operationsForTarget(opPath.Kind, opPath.TargetDir)
		entries := make([]state.DirEntry, 0, len(ops))
		for _, op := range ops {
			entries = append(entries, state.DirEntry{Name: op.Def.Name, IsDir: true})
		}
		return entries, nil
	case "op-root":
		if err := r.materializeOperationDocs(mountName, opPath); err != nil {
			return nil, err
		}
		return []state.DirEntry{
			{Name: "README.md", IsDir: false},
			{Name: "input.schema.json", IsDir: false},
			{Name: "jobs", IsDir: true},
		}, nil
	case "jobs-root":
		entries, err := r.engine.List(sessionID, mountedJobDirPath(mountName, opPath))
		if errors.Is(err, state.ErrNotFound) {
			return nil, nil
		}
		return entries, err
	case "job-root":
		return r.engine.List(sessionID, mountedJobDirPath(mountName, opPath))
	default:
		return nil, state.ErrNotFound
	}
}

func (r *Registry) readOperationPath(sessionID, mountName string, mount *compiledMount, opPath operationPath) ([]byte, error) {
	switch opPath.State {
	case "doc":
		if err := r.materializeOperationDocs(mountName, opPath); err != nil {
			return nil, err
		}
		return r.engine.Read(state.BaseWorkspaceID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, "", opPath.FileName))
	case "job-file":
		return r.engine.Read(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, opPath.FileName))
	default:
		return nil, state.ErrNotFound
	}
}

func (r *Registry) statOperationPath(sessionID, mountName string, mount *compiledMount, opPath operationPath) (*state.FileMeta, error) {
	switch opPath.State {
	case "kind-root", "op-root", "jobs-root", "job-root":
		return &state.FileMeta{Path: mountedJobDirPath(mountName, opPath), Size: 0}, nil
	case "doc":
		if err := r.materializeOperationDocs(mountName, opPath); err != nil {
			return nil, err
		}
		return r.engine.Stat(state.BaseWorkspaceID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, "", opPath.FileName))
	case "job-file":
		return r.engine.Stat(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, opPath.FileName))
	default:
		return nil, state.ErrNotFound
	}
}

func (r *Registry) materializeOperationDocs(mountName string, opPath operationPath) error {
	if opPath.Operation == nil {
		return state.ErrNotFound
	}
	schema := opPath.Operation.Def.InputSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{"type":"object"}`)
	}
	readme := renderOperationReadme(mountName, opPath)
	if _, err := r.engine.Write(state.BaseWorkspaceID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, "", "README.md"), []byte(readme)); err != nil {
		return err
	}
	if _, err := r.engine.Write(state.BaseWorkspaceID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, "", "input.schema.json"), prettyJSON(schema)); err != nil {
		return err
	}
	return nil
}

func (r *Registry) virtualEntriesForDir(sessionID, mountName string, mount *compiledMount, relDir string) []state.DirEntry {
	entries := make(map[string]state.DirEntry)

	for _, collection := range mount.Collections {
		if child, ok := collection.Path.ChildLiteral(relDir); ok {
			entries[child] = state.DirEntry{Name: child, IsDir: true}
		}
	}
	for _, resource := range mount.Resources {
		if child, ok := resource.Path.ChildLiteral(relDir); ok {
			entries[child] = state.DirEntry{Name: child, IsDir: true}
		}
	}
	if len(mount.operationsForTarget("actions", relDir)) > 0 {
		entries[".actions"] = state.DirEntry{Name: ".actions", IsDir: true}
	}
	if len(mount.operationsForTarget("queries", relDir)) > 0 {
		entries[".queries"] = state.DirEntry{Name: ".queries", IsDir: true}
	}
	if _, _, ok := mount.matchCollection(relDir); ok {
		entries["_meta.yaml"] = state.DirEntry{Name: "_meta.yaml"}
		entries["summary.md"] = state.DirEntry{Name: "summary.md"}
		entries["data.json"] = state.DirEntry{Name: "data.json"}
	}
	if _, _, ok := mount.matchResource(relDir); ok {
		entries["_meta.yaml"] = state.DirEntry{Name: "_meta.yaml"}
		entries["summary.md"] = state.DirEntry{Name: "summary.md"}
		entries["data.json"] = state.DirEntry{Name: "data.json"}
	}
	return sortedEntries(entries)
}

func (r *Registry) ensureCollectionSnapshot(sessionID, mountName string, mount *compiledMount, collection *compiledCollection, params map[string]string) error {
	return r.withLock(mountName, collection.Def.Path+"?"+renderParamsKey(params), func() error {
		if record, err := r.loadNodeRecord(mountName, collection.Def.Path, params); err == nil && !record.isExpired() {
			return nil
		}
		reqCtx, err := r.requestContext(mount, params)
		if err != nil {
			_ = r.recordMountHealth(mountName, mount, err.Error(), false)
			return err
		}
		body, headers, statusCode, fetchedURL, err := r.fetchRemote(sessionID, reqCtx, collection.Def.Method, collection.Def.RemotePath, collection.Def.Query, collection.Def.Headers)
		if err != nil {
			_ = r.recordMountHealth(mountName, mount, err.Error(), false)
			return err
		}
		now := time.Now().UTC()
		record := NodeRecord{
			Mount:         mountName,
			Path:          renderedOrDefault(collection.Def.Path, params),
			Kind:          "collection",
			SnapshotID:    fmt.Sprintf("%s-%d", mountName, now.UnixNano()),
			RemoteURL:     fetchedURL,
			RemotePath:    collection.Def.RemotePath,
			Method:        collection.Def.Method,
			StatusCode:    statusCode,
			RemoteVersion: headers["X-Remote-Version"],
			ETag:          headers["ETag"],
			LastModified:  headers["Last-Modified"],
			FetchedAt:     now.Format(time.RFC3339Nano),
			ExpiresAt:     now.Add(collection.TTL).Format(time.RFC3339Nano),
			Capabilities:  []string{"snapshot", "search_local", "history_local"},
		}
		payload, items, err := collectionPayload(body, collection.Def.ItemsField)
		if err != nil {
			record.Stale = true
			_ = r.writeNodeRecord(mountName, collection.Def.Path, params, record)
			_ = r.recordMountHealth(mountName, mount, err.Error(), false)
			return err
		}
		if err := r.writeSnapshotFiles(mountName, collection.Def.Path, params, payload, record, collection.Def.TitleField, collection.Def.BodyField, collection.Def.SummaryFields); err != nil {
			return err
		}
		for _, item := range items {
			if err := r.writeCollectionItemSnapshot(mountName, collection, params, item); err != nil {
				return err
			}
		}
		if err := r.writeNodeRecord(mountName, collection.Def.Path, params, record); err != nil {
			return err
		}
		return r.recordMountHealth(mountName, mount, "", true)
	})
}

func (r *Registry) ensureResourceSnapshot(sessionID, mountName string, mount *compiledMount, resource *compiledResource, params map[string]string) error {
	return r.withLock(mountName, resource.Def.Path+"?"+renderParamsKey(params), func() error {
		if record, err := r.loadNodeRecord(mountName, resource.Def.Path, params); err == nil && !record.isExpired() && !record.Partial {
			return nil
		}
		reqCtx, err := r.requestContext(mount, params)
		if err != nil {
			_ = r.recordMountHealth(mountName, mount, err.Error(), false)
			return err
		}
		body, headers, statusCode, fetchedURL, err := r.fetchRemote(sessionID, reqCtx, resource.Def.Method, resource.Def.RemotePath, resource.Def.Query, resource.Def.Headers)
		if err != nil {
			_ = r.recordMountHealth(mountName, mount, err.Error(), false)
			return err
		}
		now := time.Now().UTC()
		record := NodeRecord{
			Mount:         mountName,
			Path:          renderedOrDefault(resource.Def.Path, params),
			Kind:          "resource",
			SnapshotID:    fmt.Sprintf("%s-%d", mountName, now.UnixNano()),
			RemoteURL:     fetchedURL,
			RemotePath:    resource.Def.RemotePath,
			Method:        resource.Def.Method,
			StatusCode:    statusCode,
			RemoteVersion: headers["X-Remote-Version"],
			ETag:          headers["ETag"],
			LastModified:  headers["Last-Modified"],
			FetchedAt:     now.Format(time.RFC3339Nano),
			ExpiresAt:     now.Add(resource.TTL).Format(time.RFC3339Nano),
			Capabilities:  []string{"snapshot", "search_local", "history_local"},
		}
		if err := r.writeSnapshotFiles(mountName, resource.Def.Path, params, body, record, resource.Def.TitleField, resource.Def.BodyField, resource.Def.SummaryFields); err != nil {
			return err
		}
		if err := r.writeNodeRecord(mountName, resource.Def.Path, params, record); err != nil {
			return err
		}
		return r.recordMountHealth(mountName, mount, "", true)
	})
}

func (r *Registry) executeJob(sessionID, mountName string, mount *compiledMount, opPath operationPath, input []byte) error {
	start := time.Now().UTC()
	status := JobStatus{State: "running", StartedAt: start.Format(time.RFC3339Nano)}
	if _, err := r.engine.Write(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, "status.json"), prettyJSON(status)); err != nil {
		return err
	}

	userInput, control, err := parseJobInput(input)
	if err != nil {
		return r.finishJob(sessionID, mountName, opPath, start, JobResult{Method: opPath.Operation.Def.Method, Error: err.Error()}, err)
	}
	reqCtx, err := r.requestContext(mount, mergeParams(opPath.PathParams, userInput))
	if err != nil {
		return r.finishJob(sessionID, mountName, opPath, start, JobResult{Method: opPath.Operation.Def.Method, Error: err.Error()}, err)
	}

	bodyBytes := []byte(nil)
	if shouldSendBody(opPath.Operation.Def.Method) {
		bodyBytes = prettyJSON(userInput)
	}
	result, execErr := r.executeRemoteOperation(sessionID, reqCtx, *opPath.Operation, control, bodyBytes)
	if execErr == nil && shouldInvalidateTarget(opPath.Operation.Def.Method) {
		_ = r.invalidateTargetPath(opPath.PathParams, mountName, opPath.Operation.TargetDir)
	}
	return r.finishJob(sessionID, mountName, opPath, start, result, execErr)
}

func (r *Registry) finishJob(sessionID, mountName string, opPath operationPath, start time.Time, result JobResult, execErr error) error {
	finished := time.Now().UTC()
	status := JobStatus{
		State:      "succeeded",
		StartedAt:  start.Format(time.RFC3339Nano),
		FinishedAt: finished.Format(time.RFC3339Nano),
		DurationMS: finished.Sub(start).Milliseconds(),
		StatusCode: result.StatusCode,
	}
	if execErr != nil || result.Error != "" {
		status.State = "failed"
		if result.Error != "" {
			status.Error = result.Error
		} else {
			status.Error = execErr.Error()
		}
	}
	if _, err := r.engine.Write(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, "status.json"), prettyJSON(status)); err != nil {
		return err
	}
	if _, err := r.engine.Write(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, "result.json"), prettyJSON(result)); err != nil {
		return err
	}
	provenance := renderYAML(map[string]any{
		"mount":       mountName,
		"kind":        opPath.Kind,
		"operation":   opPath.Operation.Def.Name,
		"target_dir":  opPath.TargetDir,
		"job_id":      opPath.JobID,
		"started_at":  start.Format(time.RFC3339Nano),
		"finished_at": finished.Format(time.RFC3339Nano),
	})
	if _, err := r.engine.Write(sessionID, mountedJobFilePath(mountName, opPath.TargetDir, opPath.Kind, opPath.Operation.Def.Name, opPath.JobID, "provenance.yaml"), []byte(provenance)); err != nil {
		return err
	}
	if execErr != nil {
		return execErr
	}
	if result.Error != "" {
		return errors.New(result.Error)
	}
	return nil
}

func (r *Registry) executeRemoteOperation(sessionID string, ctx requestContext, op compiledJobOperation, control jobControl, body []byte) (JobResult, error) {
	targetPath, err := op.RemotePath.Render(ctx.params)
	if err != nil {
		return JobResult{Method: op.Def.Method, Error: err.Error()}, err
	}
	requestURL, err := buildRemoteURL(ctx.baseURL, targetPath, op.Def.Query, ctx.params)
	if err != nil {
		return JobResult{Method: op.Def.Method, Error: err.Error()}, err
	}
	headers := make(map[string]string, len(op.Def.Headers)+len(control.Headers)+3)
	for key, value := range op.Def.Headers {
		rendered, err := interpolateString(value, ctx.params)
		if err != nil {
			return JobResult{Method: op.Def.Method, Error: err.Error()}, err
		}
		headers[key] = rendered
	}
	if ctx.auth != nil {
		headers[ctx.auth.Name] = ctx.auth.Value
	}
	if control.IfMatch != "" {
		headers["If-Match"] = control.IfMatch
	}
	if control.IdempotencyKey != "" && shouldInvalidateTarget(op.Def.Method) {
		headers["Idempotency-Key"] = control.IdempotencyKey
	}
	for key, value := range control.Headers {
		headers[key] = value
	}
	if len(body) > 0 {
		if _, ok := headers["Content-Type"]; !ok {
			headers["Content-Type"] = "application/json"
		}
	}
	timeout := op.Timeout
	if timeout <= 0 {
		timeout = defaultJobTimeout
	}
	result := JobResult{Method: op.Def.Method, URL: stripURLSecrets(requestURL)}
	httpResult, err := r.httpAction(sessionID, action.HTTPRequest{
		Method:    op.Def.Method,
		URL:       requestURL,
		Headers:   headers,
		Body:      string(body),
		TimeoutMS: int(timeout.Milliseconds()),
	})
	result.StatusCode = httpResult.StatusCode
	result.Headers = httpResult.Headers
	result.Body = httpResult.Body
	result.DurationMS = httpResult.DurationMS
	result.Truncated = httpResult.Truncated
	if err != nil {
		if httpResult.Error != "" {
			result.Error = httpResult.Error
		} else {
			result.Error = err.Error()
		}
		return result, err
	}
	if httpResult.Error != "" {
		result.Error = httpResult.Error
		return result, errors.New(result.Error)
	}
	if result.StatusCode >= 400 {
		result.Error = fmt.Sprintf("remote API returned status %d", result.StatusCode)
		return result, errors.New(result.Error)
	}
	return result, nil
}

func (r *Registry) requestContext(mount *compiledMount, params map[string]string) (requestContext, error) {
	ctx := requestContext{
		baseURL: strings.TrimRight(mount.Manifest.BaseURL, "/"),
		params:  make(map[string]string, len(params)+8),
	}
	for key, value := range params {
		ctx.params[key] = value
	}
	if mount.Manifest.AuthProfile != "" {
		header, err := r.authHeader(mount.Manifest.AuthProfile)
		if err != nil {
			return requestContext{}, err
		}
		ctx.auth = &header
	}
	return ctx, nil
}

type resolvedHeader struct {
	Name  string
	Value string
}

func (r *Registry) authHeader(name string) (resolvedHeader, error) {
	profile, ok := r.cfg.AuthProfiles[name]
	if !ok {
		return resolvedHeader{}, fmt.Errorf("auth profile %q is not configured", name)
	}
	if strings.ToLower(strings.TrimSpace(profile.Type)) != "header_env" {
		return resolvedHeader{}, fmt.Errorf("auth profile %q uses unsupported type %q", name, profile.Type)
	}
	value := strings.TrimSpace(getenv(profile.EnvVar))
	if value == "" {
		return resolvedHeader{}, fmt.Errorf("auth profile %q env var %q is empty", name, profile.EnvVar)
	}
	headerName := strings.TrimSpace(profile.Header)
	if headerName == "" {
		headerName = "Authorization"
	}
	headerValue := value
	if prefix := strings.TrimSpace(profile.Prefix); prefix != "" {
		headerValue = prefix + " " + value
	}
	return resolvedHeader{Name: headerName, Value: headerValue}, nil
}

var getenv = func(key string) string {
	return os.Getenv(key)
}

func (r *Registry) httpAction(sessionID string, req action.HTTPRequest) (action.HTTPResult, error) {
	sessionID = state.NormalizeWorkspaceID(sessionID)
	return action.New(r.cfg, vfs.New(r.engine, sessionID, nil), r.engine).HTTP(req)
}

func buildRemoteURL(baseURL, remotePath string, query map[string]string, params map[string]string) (string, error) {
	renderedPath, err := parseTemplate(remotePath, true)
	if err != nil {
		return "", err
	}
	pathValue, err := renderedPath.Render(params)
	if err != nil {
		return "", err
	}
	queryString, err := renderQuery(query, params)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + pathValue)
	if err != nil {
		return "", err
	}
	if queryString != "" {
		u.RawQuery = queryString
	}
	return u.String(), nil
}

func (r *Registry) fetchRemote(sessionID string, ctx requestContext, method, remotePath string, query, headers map[string]string) ([]byte, map[string]string, int, string, error) {
	requestURL, err := buildRemoteURL(ctx.baseURL, remotePath, query, ctx.params)
	if err != nil {
		return nil, nil, 0, "", err
	}
	requestHeaders := make(map[string]string, len(headers)+1)
	if ctx.auth != nil {
		requestHeaders[ctx.auth.Name] = ctx.auth.Value
	}
	for key, value := range headers {
		rendered, err := interpolateString(value, ctx.params)
		if err != nil {
			return nil, nil, 0, "", err
		}
		requestHeaders[key] = rendered
	}
	result, err := r.httpAction(sessionID, action.HTTPRequest{
		Method:  method,
		URL:     requestURL,
		Headers: requestHeaders,
	})
	if err != nil {
		return nil, nil, 0, "", err
	}
	if result.Error != "" {
		return nil, nil, result.StatusCode, stripURLSecrets(requestURL), errors.New(result.Error)
	}
	if result.StatusCode >= 400 {
		return nil, nil, result.StatusCode, stripURLSecrets(requestURL), fmt.Errorf("remote API returned status %d: %s", result.StatusCode, strings.TrimSpace(result.Body))
	}
	return []byte(result.Body), result.Headers, result.StatusCode, stripURLSecrets(requestURL), nil
}

func (r *Registry) writeSnapshotFiles(mountName, templatePath string, params map[string]string, payload []byte, record NodeRecord, titleField, bodyField string, summaryFields []string) error {
	dir, err := renderMountedDir(templatePath, params)
	if err != nil {
		return err
	}
	normalizedPayload := prettyJSON(payload)
	if _, err := r.engine.Write(state.BaseWorkspaceID, mountedFilePath(mountName, path.Join(dir, "data.json")), normalizedPayload); err != nil {
		return err
	}
	summary := renderSummary(dir, normalizedPayload, titleField, bodyField, summaryFields)
	if _, err := r.engine.Write(state.BaseWorkspaceID, mountedFilePath(mountName, path.Join(dir, "summary.md")), []byte(summary)); err != nil {
		return err
	}
	if _, err := r.engine.Write(state.BaseWorkspaceID, mountedFilePath(mountName, path.Join(dir, "_meta.yaml")), []byte(renderNodeYAML(record))); err != nil {
		return err
	}
	return nil
}

func (r *Registry) writeCollectionItemSnapshot(mountName string, collection *compiledCollection, params map[string]string, item map[string]any) error {
	itemID, ok := itemString(item, collection.Def.ItemIDField)
	if !ok || strings.Contains(itemID, "/") || strings.TrimSpace(itemID) == "" {
		return nil
	}
	itemSegment, err := renderItemSegment(collection.Def.ItemPathSegment, item)
	if err != nil {
		return nil
	}
	itemPath := path.Join(collection.Def.Path, itemSegment)
	itemParams := cloneMap(params)
	itemParams[collection.Def.ItemIDField] = itemID
	itemBody, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	record := NodeRecord{
		Mount:        mountName,
		Path:         itemPath,
		Kind:         "resource",
		SnapshotID:   fmt.Sprintf("%s-partial-%s", mountName, itemID),
		Method:       collection.Def.Method,
		RemotePath:   collection.Def.RemotePath,
		FetchedAt:    time.Now().UTC().Format(time.RFC3339Nano),
		ExpiresAt:    time.Now().UTC().Add(collection.TTL).Format(time.RFC3339Nano),
		Partial:      true,
		Capabilities: []string{"snapshot", "partial"},
	}
	if err := r.writeSnapshotFiles(mountName, itemPath, itemParams, itemBody, record, collection.Def.TitleField, collection.Def.BodyField, collection.Def.SummaryFields); err != nil {
		return err
	}
	return r.writeNodeRecord(mountName, itemPath, itemParams, record)
}

func (r *Registry) loadNodeRecord(mountName, templatePath string, params map[string]string) (NodeRecord, error) {
	data, err := r.engine.Read(state.BaseWorkspaceID, nodeRecordPath(mountName, templatePath, params))
	if err != nil {
		return NodeRecord{}, err
	}
	var record NodeRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return NodeRecord{}, err
	}
	return record, nil
}

func (r *Registry) writeNodeRecord(mountName, templatePath string, params map[string]string, record NodeRecord) error {
	if _, err := r.engine.Write(state.BaseWorkspaceID, nodeRecordPath(mountName, templatePath, params), prettyJSON(record)); err != nil {
		return err
	}
	return nil
}

func (r *Registry) materializeMountSystemFiles(name string, mount *compiledMount, lastError string) error {
	data, err := json.MarshalIndent(mount.Manifest, "", "  ")
	if err != nil {
		return err
	}
	if _, err := r.engine.Write(state.BaseWorkspaceID, sysMountPath(name, "manifest.json"), append(data, '\n')); err != nil {
		return err
	}
	if err := r.recordMountHealth(name, mount, lastError, false); err != nil {
		return err
	}
	summary := renderMountSummary(name, mount)
	if _, err := r.engine.Write(state.BaseWorkspaceID, sysMountPath(name, "summary.md"), []byte(summary)); err != nil {
		return err
	}
	return nil
}

func (r *Registry) recordMountHealth(name string, mount *compiledMount, lastError string, success bool) error {
	existing := MountHealth{}
	if data, err := r.engine.Read(state.BaseWorkspaceID, sysMountPath(name, "health.json")); err == nil {
		_ = json.Unmarshal(data, &existing)
	}
	health := MountHealth{
		Name:           name,
		Kind:           mount.Manifest.Kind,
		BaseURL:        mount.Manifest.BaseURL,
		AuthProfile:    mount.Manifest.AuthProfile,
		AuthReady:      mount.Manifest.AuthProfile == "",
		Resources:      len(mount.Resources),
		Collections:    len(mount.Collections),
		Queries:        len(mount.Queries),
		Actions:        len(mount.Actions),
		LastCheckedAt:  time.Now().UTC().Format(time.RFC3339Nano),
		CapabilityMode: "snapshot_materialized",
		LastSuccessAt:  existing.LastSuccessAt,
		LastError:      existing.LastError,
	}
	if mount.Manifest.AuthProfile != "" {
		if _, err := r.authHeader(mount.Manifest.AuthProfile); err == nil {
			health.AuthReady = true
		} else {
			health.AuthError = err.Error()
		}
	}
	if success {
		health.LastSuccessAt = health.LastCheckedAt
		health.LastError = ""
	}
	if lastError != "" {
		health.LastError = lastError
	}
	if _, err := r.engine.Write(state.BaseWorkspaceID, sysMountPath(name, "health.json"), prettyJSON(health)); err != nil {
		return err
	}
	return nil
}

func (r *Registry) invalidateTargetPath(params map[string]string, mountName string, target pathTemplate) error {
	rendered, err := target.Render(params)
	if err != nil {
		return err
	}
	_, _ = r.engine.Delete(state.BaseWorkspaceID, nodeRecordPath(mountName, rendered, nil))
	return nil
}

func (r *Registry) engineEntries(sessionID, dirPath string) []state.DirEntry {
	entries, err := r.engine.List(sessionID, dirPath)
	if err != nil {
		return nil
	}
	return entries
}

func (r *Registry) withLock(mountName, key string, fn func() error) error {
	lockKey := mountName + ":" + key
	value, _ := r.locks.LoadOrStore(lockKey, &sync.Mutex{})
	mu := value.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()
	return fn()
}

func (n NodeRecord) isExpired() bool {
	if strings.TrimSpace(n.ExpiresAt) == "" {
		return true
	}
	expiresAt, err := time.Parse(time.RFC3339Nano, n.ExpiresAt)
	if err != nil {
		return true
	}
	return !time.Now().UTC().Before(expiresAt)
}

type jobControl struct {
	IfMatch        string
	IdempotencyKey string
	Headers        map[string]string
}

func parseJobInput(data []byte) (map[string]any, jobControl, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return map[string]any{}, jobControl{}, nil
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, jobControl{}, fmt.Errorf("job input must be valid JSON: %w", err)
	}
	control := jobControl{}
	if raw, ok := payload["_slate"].(map[string]any); ok {
		if value, ok := raw["if_match"].(string); ok {
			control.IfMatch = value
		}
		if value, ok := raw["idempotency_key"].(string); ok {
			control.IdempotencyKey = value
		}
		if headers, ok := raw["headers"].(map[string]any); ok {
			control.Headers = make(map[string]string, len(headers))
			for key, value := range headers {
				control.Headers[key] = fmt.Sprint(value)
			}
		}
		delete(payload, "_slate")
	}
	return payload, control, nil
}

func shouldSendBody(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "POST", "PUT", "PATCH":
		return true
	default:
		return false
	}
}

func shouldInvalidateTarget(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "POST", "PUT", "PATCH", "DELETE":
		return true
	default:
		return false
	}
}

func mergeParams(pathParams map[string]string, input map[string]any) map[string]string {
	out := cloneMap(pathParams)
	for key, value := range input {
		out[key] = fmt.Sprint(value)
	}
	return out
}

func cloneMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func collectionPayload(body []byte, itemsField string) ([]byte, []map[string]any, error) {
	var payload any
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, nil, err
	}
	var rawItems []any
	switch typed := payload.(type) {
	case []any:
		rawItems = typed
	case map[string]any:
		if itemsField == "" {
			return prettyJSON(payload), nil, nil
		}
		itemsValue, ok := typed[itemsField].([]any)
		if !ok {
			return nil, nil, fmt.Errorf("items_field %q did not resolve to an array", itemsField)
		}
		rawItems = itemsValue
	default:
		return prettyJSON(payload), nil, nil
	}
	items := make([]map[string]any, 0, len(rawItems))
	for _, item := range rawItems {
		if object, ok := item.(map[string]any); ok {
			items = append(items, object)
		}
	}
	return prettyJSON(payload), items, nil
}

func renderMountedDir(templatePath string, params map[string]string) (string, error) {
	tpl, err := parseTemplate(templatePath, false)
	if err != nil {
		return "", err
	}
	return tpl.Render(params)
}

func prettyJSON(v any) []byte {
	switch typed := v.(type) {
	case []byte:
		var payload any
		if err := json.Unmarshal(typed, &payload); err == nil {
			data, _ := json.MarshalIndent(payload, "", "  ")
			return append(data, '\n')
		}
		return append(bytes.TrimSpace(typed), '\n')
	default:
		data, _ := json.MarshalIndent(v, "", "  ")
		return append(data, '\n')
	}
}

func renderSummary(relDir string, payload []byte, titleField, bodyField string, summaryFields []string) string {
	var data any
	if err := json.Unmarshal(payload, &data); err != nil {
		return "# " + relDir + "\n\nRaw payload available in data.json.\n"
	}
	var lines []string
	lines = append(lines, "# "+path.Base(relDir))
	switch typed := data.(type) {
	case []any:
		lines = append(lines, "", fmt.Sprintf("Items: %d", len(typed)))
	case map[string]any:
		if title, ok := itemString(typed, titleField); ok && titleField != "" {
			lines = []string{"# " + title}
		}
		if body, ok := itemString(typed, bodyField); ok && bodyField != "" {
			lines = append(lines, "", body)
		}
		for _, field := range summaryFields {
			if value, ok := typed[field]; ok {
				lines = append(lines, "", fmt.Sprintf("- %s: %v", field, value))
			}
		}
	default:
		lines = append(lines, "", "Snapshot materialized into data.json.")
	}
	lines = append(lines, "", "This directory is a materialized Slate snapshot of a remote API resource.")
	return strings.Join(lines, "\n") + "\n"
}

func renderNodeYAML(record NodeRecord) string {
	return renderYAML(map[string]any{
		"mount":          record.Mount,
		"path":           record.Path,
		"kind":           record.Kind,
		"snapshot_id":    record.SnapshotID,
		"remote_url":     record.RemoteURL,
		"remote_path":    record.RemotePath,
		"method":         record.Method,
		"status_code":    record.StatusCode,
		"remote_version": record.RemoteVersion,
		"etag":           record.ETag,
		"last_modified":  record.LastModified,
		"fetched_at":     record.FetchedAt,
		"expires_at":     record.ExpiresAt,
		"stale":          record.Stale,
		"partial":        record.Partial,
		"capabilities":   record.Capabilities,
	})
}

func renderMountSummary(name string, mount *compiledMount) string {
	lines := []string{
		"# " + name,
		"",
		"Kind: " + mount.Manifest.Kind,
		"Base URL: " + mount.Manifest.BaseURL,
	}
	if mount.Manifest.Description != "" {
		lines = append(lines, "", mount.Manifest.Description)
	}
	lines = append(lines,
		"",
		fmt.Sprintf("- Resources: %d", len(mount.Resources)),
		fmt.Sprintf("- Collections: %d", len(mount.Collections)),
		fmt.Sprintf("- Queries: %d", len(mount.Queries)),
		fmt.Sprintf("- Actions: %d", len(mount.Actions)),
		"",
		"This mount materializes remote API responses into local Slate snapshots under /mnt/"+name+".",
	)
	return strings.Join(lines, "\n") + "\n"
}

func renderOperationReadme(mountName string, opPath operationPath) string {
	lines := []string{
		"# " + opPath.Operation.Def.Name,
		"",
		"Mount: " + mountName,
		"Kind: " + opPath.Kind,
		"Method: " + opPath.Operation.Def.Method,
		"Remote path: " + opPath.Operation.Def.RemotePath,
	}
	if opPath.Operation.Def.Description != "" {
		lines = append(lines, "", opPath.Operation.Def.Description)
	}
	lines = append(lines,
		"",
		"Create a job by writing JSON to jobs/<job-id>/input.json.",
		"Reserved control fields live under _slate: if_match, idempotency_key, headers.",
	)
	return strings.Join(lines, "\n") + "\n"
}

func renderYAML(values map[string]any) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var lines []string
	for _, key := range keys {
		value := values[key]
		switch typed := value.(type) {
		case nil:
			continue
		case []string:
			if len(typed) == 0 {
				continue
			}
			lines = append(lines, key+":")
			for _, item := range typed {
				lines = append(lines, "  - "+yamlScalar(item))
			}
		case bool:
			lines = append(lines, fmt.Sprintf("%s: %t", key, typed))
		case int:
			lines = append(lines, fmt.Sprintf("%s: %d", key, typed))
		case string:
			if strings.TrimSpace(typed) == "" {
				continue
			}
			lines = append(lines, fmt.Sprintf("%s: %s", key, yamlScalar(typed)))
		default:
			lines = append(lines, fmt.Sprintf("%s: %s", key, yamlScalar(fmt.Sprint(typed))))
		}
	}
	return strings.Join(lines, "\n") + "\n"
}

func yamlScalar(value string) string {
	if value == "" {
		return `""`
	}
	if strings.ContainsAny(value, ":\n#[]{}") || strings.HasPrefix(value, " ") || strings.HasSuffix(value, " ") {
		quoted, _ := json.Marshal(value)
		return string(quoted)
	}
	return value
}

func stripURLSecrets(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}

func renderParamsKey(params map[string]string) string {
	if len(params) == 0 {
		return "root"
	}
	keys := make([]string, 0, len(params))
	for key := range params {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+params[key])
	}
	return strings.Join(parts, "&")
}

func mountedDirPath(mountName, rel string) string {
	if rel == "" {
		return path.Join("/mnt", mountName)
	}
	return path.Join("/mnt", mountName, rel)
}

func mountedFilePath(mountName, rel string) string {
	return mountedDirPath(mountName, rel)
}

func sysMountPath(name, rel string) string {
	if rel == "" {
		return path.Join("/sys/mounts", name)
	}
	return path.Join("/sys/mounts", name, rel)
}

func nodeRecordPath(mountName, templatePath string, params map[string]string) string {
	rendered := templatePath
	if len(params) > 0 {
		if tpl, err := parseTemplate(templatePath, false); err == nil {
			if pathValue, err := tpl.Render(params); err == nil {
				rendered = pathValue
			}
		}
	}
	if strings.TrimSpace(rendered) == "" {
		rendered = "root"
	}
	return sysMountPath(mountName, path.Join("nodes", rendered+".json"))
}

func mountedJobDirPath(mountName string, opPath operationPath) string {
	parts := []string{"/mnt", mountName}
	if opPath.TargetDir != "" {
		parts = append(parts, strings.Split(opPath.TargetDir, "/")...)
	}
	parts = append(parts, "."+opPath.Kind, opPath.Operation.Def.Name)
	if opPath.State == "jobs-root" || opPath.JobID != "" {
		parts = append(parts, "jobs")
	}
	if opPath.JobID != "" {
		parts = append(parts, opPath.JobID)
	}
	return path.Join(parts...)
}

func mountedJobFilePath(mountName, targetDir, kind, name, jobID, fileName string) string {
	parts := []string{"/mnt", mountName}
	if targetDir != "" {
		parts = append(parts, strings.Split(targetDir, "/")...)
	}
	parts = append(parts, "."+kind, name)
	if jobID != "" {
		parts = append(parts, "jobs", jobID)
	}
	if fileName != "" {
		parts = append(parts, fileName)
	}
	return path.Join(parts...)
}

func cleanRelPath(rel string) string {
	return strings.Trim(path.Clean("/"+strings.TrimSpace(rel)), "/")
}

func splitParentFile(rel string) (string, string) {
	rel = cleanRelPath(rel)
	if rel == "" {
		return "", ""
	}
	return strings.Trim(strings.TrimPrefix(path.Dir("/"+rel), "/"), "/"), path.Base(rel)
}

func sortedEntries(entries map[string]state.DirEntry) []state.DirEntry {
	out := make([]state.DirEntry, 0, len(entries))
	for _, entry := range entries {
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name == out[j].Name {
			return !out[i].IsDir && out[j].IsDir
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func itemString(item map[string]any, field string) (string, bool) {
	if strings.TrimSpace(field) == "" {
		return "", false
	}
	value, ok := item[field]
	if !ok {
		return "", false
	}
	return fmt.Sprint(value), true
}

func renderItemSegment(pattern string, item map[string]any) (string, error) {
	if !strings.Contains(pattern, "{") {
		return pattern, nil
	}
	tpl, err := parseTemplate(pattern, false)
	if err != nil {
		return "", err
	}
	values := make(map[string]string, len(item))
	for key, value := range item {
		values[key] = fmt.Sprint(value)
	}
	return tpl.Render(values)
}

func renderedOrDefault(templatePath string, params map[string]string) string {
	rendered, err := renderMountedDir(templatePath, params)
	if err != nil {
		return templatePath
	}
	return rendered
}
