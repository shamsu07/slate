package vfs

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/state"
)

const maxPathLen = 4096

func validatePath(path string) error {
	if len(path) > maxPathLen {
		return fmt.Errorf("%w: path exceeds %d bytes", state.ErrPathInvalid, maxPathLen)
	}
	for i := 0; i < len(path); i++ {
		if path[i] == 0 {
			return fmt.Errorf("%w: path contains null byte", state.ErrPathInvalid)
		}
	}
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("%w: path must start with /", state.ErrPathInvalid)
	}
	for _, part := range strings.Split(path, "/") {
		if part == ".." {
			return fmt.Errorf("%w: path contains '..' component", state.ErrPathInvalid)
		}
	}
	return nil
}

const (
	historyPrefix = ".history"
	maxHistoryN   = 50
)

func HistoryDepthLimit() int {
	return maxHistoryN
}

type VFS struct {
	providers map[string]provider.Provider
	engine    *state.Engine
	sessionID string
}

type SearchMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

func New(engine *state.Engine, sessionID string, providers map[string]provider.Provider) *VFS {
	return &VFS{
		providers: providers,
		engine:    engine,
		sessionID: sessionID,
	}
}

func (v *VFS) SessionID() string { return v.sessionID }

func (v *VFS) WithSession(sessionID string) *VFS {
	return &VFS{
		providers: v.providers,
		engine:    v.engine,
		sessionID: sessionID,
	}
}

func (v *VFS) ValidateWorkspacePath(path string) error {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return err
	}
	if path == "/" {
		return nil
	}
	if _, ok := parseHistoryPath(path); ok {
		return nil
	}
	if _, _, ok := v.resolveProvider(path); !ok {
		return v.noProviderPathError(path)
	}
	return nil
}

type historyRef struct {
	n    int    // -1 means listing .history/ itself
	path string // empty means listing HEAD~N/
}

func (v *VFS) Stat(path string) (*state.FileMeta, error) {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return nil, err
	}

	if path == "/" {
		return &state.FileMeta{Path: "/", Size: 0}, nil
	}

	// History virtual directory
	if ref, ok := parseHistoryPath(path); ok {
		return v.statHistory(ref)
	}

	// Provider prefix directory
	clean := strings.TrimPrefix(path, "/")
	if _, ok := v.providers[clean]; ok {
		return &state.FileMeta{Path: path, Size: 0}, nil
	}

	prov, rel, ok := v.resolveProvider(path)
	if !ok {
		return nil, v.noProviderPathError(path)
	}

	meta, err := prov.Stat(v.sessionID, rel)
	if err == nil {
		return meta, nil
	}

	// Try as directory
	entries, err := prov.List(v.sessionID, rel)
	if err == nil && len(entries) > 0 {
		return &state.FileMeta{Path: path, Size: 0}, nil
	}

	return nil, state.ErrNotFound
}

func (v *VFS) PathState(path string) (state.PathState, error) {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return state.PathState{}, err
	}
	if _, ok := parseHistoryPath(path); ok {
		return state.PathState{}, fmt.Errorf("%w: path state does not support history paths", state.ErrPathInvalid)
	}
	if err := v.ValidateWorkspacePath(path); err != nil {
		return state.PathState{}, err
	}
	if v.IsDir(path) {
		return state.PathState{}, fmt.Errorf("%w: path state only supports files", state.ErrPathInvalid)
	}
	return v.engine.PathState(v.sessionID, path)
}

func (v *VFS) IsDir(path string) bool {
	path = cleanPath(path)

	if path == "/" {
		return true
	}

	if ref, ok := parseHistoryPath(path); ok {
		return ref.n == -1 || ref.path == ""
	}

	clean := strings.TrimPrefix(path, "/")
	if _, ok := v.providers[clean]; ok {
		return true
	}

	prov, rel, ok := v.resolveProvider(path)
	if !ok {
		return false
	}

	// If it stats as a file, it's not a dir
	if _, err := prov.Stat(v.sessionID, rel); err == nil {
		return false
	}

	// Check if it has children
	entries, err := prov.List(v.sessionID, rel)
	return err == nil && len(entries) > 0
}

func (v *VFS) Read(path string) ([]byte, error) {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return nil, err
	}

	if ref, ok := parseHistoryPath(path); ok {
		return v.readHistory(ref)
	}

	prov, rel, ok := v.resolveProvider(path)
	if !ok {
		return nil, v.noProviderPathError(path)
	}

	return prov.Read(v.sessionID, rel)
}

func (v *VFS) Write(path string, data []byte) error {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return err
	}

	if _, ok := parseHistoryPath(path); ok {
		return fmt.Errorf("history is read-only")
	}

	prov, rel, ok := v.resolveProvider(path)
	if !ok {
		return v.noProviderPathError(path)
	}

	_, err := prov.Write(v.sessionID, rel, data)
	return err
}

func (v *VFS) Delete(path string) error {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return err
	}

	if _, ok := parseHistoryPath(path); ok {
		return fmt.Errorf("history is read-only")
	}

	prov, rel, ok := v.resolveProvider(path)
	if !ok {
		return v.noProviderPathError(path)
	}

	_, err := prov.Delete(v.sessionID, rel)
	return err
}

func (v *VFS) List(dirPath string) ([]state.DirEntry, error) {
	dirPath = cleanPath(dirPath)
	if err := validatePath(dirPath); err != nil {
		return nil, err
	}

	if dirPath == "/" {
		var entries []state.DirEntry
		prefixes := make([]string, 0, len(v.providers))
		for prefix := range v.providers {
			prefixes = append(prefixes, prefix)
		}
		sort.Strings(prefixes)
		for _, prefix := range prefixes {
			entries = append(entries, state.DirEntry{Name: prefix, IsDir: true})
		}
		entries = append(entries, state.DirEntry{Name: historyPrefix, IsDir: true})
		return entries, nil
	}

	if ref, ok := parseHistoryPath(dirPath); ok {
		return v.listHistory(ref)
	}

	prov, rel, ok := v.resolveProvider(dirPath)
	if !ok {
		return nil, v.noProviderPathError(dirPath)
	}

	return prov.List(v.sessionID, rel)
}

func (v *VFS) Rename(oldPath, newPath string) error {
	oldPath = cleanPath(oldPath)
	newPath = cleanPath(newPath)
	if err := validatePath(oldPath); err != nil {
		return err
	}
	if err := validatePath(newPath); err != nil {
		return err
	}

	if _, ok := parseHistoryPath(oldPath); ok {
		return fmt.Errorf("history is read-only")
	}
	if _, ok := parseHistoryPath(newPath); ok {
		return fmt.Errorf("history is read-only")
	}
	if oldPath == newPath {
		return nil
	}
	if v.IsDir(oldPath) {
		return v.renameDir(oldPath, newPath)
	}

	oldProv, oldRel, ok := v.resolveProvider(oldPath)
	if !ok {
		return v.noProviderPathError(oldPath)
	}
	newProv, newRel, ok := v.resolveProvider(newPath)
	if !ok {
		return v.noProviderPathError(newPath)
	}

	data, err := oldProv.Read(v.sessionID, oldRel)
	if err != nil {
		return err
	}

	if _, err := newProv.Write(v.sessionID, newRel, data); err != nil {
		return err
	}
	if _, err := oldProv.Delete(v.sessionID, oldRel); err != nil {
		return err
	}
	return nil
}

func (v *VFS) DeleteAll(path string) error {
	path = cleanPath(path)
	if err := validatePath(path); err != nil {
		return err
	}
	if _, ok := parseHistoryPath(path); ok {
		return fmt.Errorf("history is read-only")
	}
	if path == "/" {
		return fmt.Errorf("%w: cannot remove /", state.ErrPathInvalid)
	}
	if !v.IsDir(path) {
		return v.Delete(path)
	}

	entries, err := v.List(path)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		child := joinPath(path, entry.Name)
		if entry.IsDir {
			if err := v.DeleteAll(child); err != nil {
				return err
			}
			continue
		}
		if err := v.Delete(child); err != nil {
			return err
		}
	}
	return nil
}

func (v *VFS) renameDir(oldPath, newPath string) error {
	if isSameOrDescendantPath(newPath, oldPath) {
		return fmt.Errorf("%w: cannot rename a directory into itself", state.ErrPathInvalid)
	}
	files, err := v.collectFiles(oldPath)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return state.ErrNotFound
	}

	for _, oldFile := range files {
		data, err := v.Read(oldFile)
		if err != nil {
			return err
		}
		newFile := replacePathPrefix(oldFile, oldPath, newPath)
		if err := v.Write(newFile, data); err != nil {
			return err
		}
	}
	for i := len(files) - 1; i >= 0; i-- {
		if err := v.Delete(files[i]); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	return nil
}

func (v *VFS) Search(rootPath, query string, limit int) ([]SearchMatch, error) {
	rootPath = cleanPath(rootPath)
	if err := validatePath(rootPath); err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("%w: search query must not be empty", state.ErrPathInvalid)
	}
	if _, ok := parseHistoryPath(rootPath); ok {
		return nil, fmt.Errorf("%w: search does not support history paths", state.ErrPathInvalid)
	}
	if limit <= 0 {
		limit = 50
	}
	if err := v.ValidateWorkspacePath(rootPath); err != nil {
		return nil, err
	}

	matches := make([]SearchMatch, 0, min(limit, 16))
	if err := v.searchPath(rootPath, query, limit, &matches); err != nil {
		return nil, err
	}
	return matches, nil
}

// History helpers

func (v *VFS) statHistory(ref *historyRef) (*state.FileMeta, error) {
	if ref.n == -1 || ref.path == "" {
		return &state.FileMeta{Path: "", Size: 0}, nil
	}

	commitID, err := v.engine.HeadMinusNForPath(v.sessionID, ref.path, ref.n)
	if err != nil {
		// Might be a directory prefix
		return &state.FileMeta{Path: ref.path, Size: 0}, nil
	}
	data, err := v.engine.ReadAt(v.sessionID, ref.path, commitID)
	if err != nil {
		return &state.FileMeta{Path: ref.path, Size: 0}, nil
	}
	return &state.FileMeta{Path: ref.path, Size: int64(len(data))}, nil
}

func (v *VFS) readHistory(ref *historyRef) ([]byte, error) {
	if ref.n == -1 || ref.path == "" {
		return nil, fmt.Errorf("cannot read directory")
	}

	commitID, err := v.engine.HeadMinusNForPath(v.sessionID, ref.path, ref.n)
	if err != nil {
		return nil, state.ErrNotFound
	}
	return v.engine.ReadAt(v.sessionID, ref.path, commitID)
}

func (v *VFS) listHistory(ref *historyRef) ([]state.DirEntry, error) {
	if ref.n == -1 {
		entries := make([]state.DirEntry, maxHistoryN)
		for i := 1; i <= maxHistoryN; i++ {
			entries[i-1] = state.DirEntry{
				Name:  fmt.Sprintf("HEAD~%d", i),
				IsDir: true,
			}
		}
		return entries, nil
	}
	// Under HEAD~N, list provider prefixes
	providerNames := make([]string, 0, len(v.providers))
	for prefix := range v.providers {
		providerNames = append(providerNames, prefix)
	}
	sort.Strings(providerNames)

	entries := make([]state.DirEntry, 0, len(providerNames))
	for _, prefix := range providerNames {
		entries = append(entries, state.DirEntry{Name: prefix, IsDir: true})
	}
	return entries, nil
}

// Internal helpers

func (v *VFS) resolveProvider(path string) (provider.Provider, string, bool) {
	clean := strings.TrimPrefix(path, "/")
	parts := strings.SplitN(clean, "/", 2)
	if len(parts) == 0 {
		return nil, "", false
	}
	p, ok := v.providers[parts[0]]
	if !ok {
		return nil, "", false
	}
	rel := ""
	if len(parts) > 1 {
		rel = parts[1]
	}
	return p, rel, true
}

func (v *VFS) noProviderPathError(path string) error {
	return fmt.Errorf("%w: expected a provider-prefixed path such as %s; got %s", state.ErrPathInvalid, v.providerPathHint(), path)
}

func (v *VFS) providerPathHint() string {
	if len(v.providers) == 0 {
		return "/mem/..."
	}

	prefixes := make([]string, 0, len(v.providers))
	for prefix := range v.providers {
		prefixes = append(prefixes, fmt.Sprintf("/%s/...", prefix))
	}
	sort.Strings(prefixes)
	return strings.Join(prefixes, " or ")
}

func (v *VFS) searchPath(path, query string, limit int, matches *[]SearchMatch) error {
	if len(*matches) >= limit {
		return nil
	}

	if v.IsDir(path) {
		entries, err := v.List(path)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if path == "/" && entry.Name == historyPrefix {
				continue
			}
			child := joinPath(path, entry.Name)
			if err := v.searchPath(child, query, limit, matches); err != nil {
				return err
			}
			if len(*matches) >= limit {
				return nil
			}
		}
		return nil
	}

	data, err := v.Read(path)
	if err != nil {
		return err
	}
	for i, line := range bytes.Split(data, []byte{'\n'}) {
		if len(*matches) >= limit {
			return nil
		}
		text := string(line)
		if strings.Contains(text, query) {
			*matches = append(*matches, SearchMatch{
				Path: path,
				Line: i + 1,
				Text: text,
			})
		}
	}
	return nil
}

func (v *VFS) collectFiles(path string) ([]string, error) {
	if !v.IsDir(path) {
		if _, err := v.Read(path); err != nil {
			return nil, err
		}
		return []string{path}, nil
	}

	entries, err := v.List(path)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		child := joinPath(path, entry.Name)
		if entry.IsDir {
			childFiles, err := v.collectFiles(child)
			if err != nil {
				return nil, err
			}
			files = append(files, childFiles...)
			continue
		}
		files = append(files, child)
	}
	return files, nil
}

func joinPath(base, name string) string {
	if base == "/" {
		return "/" + name
	}
	return base + "/" + name
}

func parseHistoryPath(fullPath string) (*historyRef, bool) {
	parts := strings.SplitN(strings.TrimPrefix(fullPath, "/"), "/", 3)
	if len(parts) < 1 || parts[0] != historyPrefix {
		return nil, false
	}
	if len(parts) < 2 {
		return &historyRef{n: -1}, true
	}

	head := parts[1]
	if !strings.HasPrefix(head, "HEAD~") {
		return nil, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(head, "HEAD~"))
	if err != nil || n < 1 || n > maxHistoryN {
		return nil, false
	}

	var path string
	if len(parts) == 3 {
		path = "/" + parts[2]
	}
	return &historyRef{n: n, path: path}, true
}

func isSameOrDescendantPath(path, root string) bool {
	path = cleanPath(path)
	root = cleanPath(root)
	if path == root {
		return true
	}
	return strings.HasPrefix(path, root+"/")
}

func replacePathPrefix(path, oldPrefix, newPrefix string) string {
	path = cleanPath(path)
	oldPrefix = cleanPath(oldPrefix)
	newPrefix = cleanPath(newPrefix)
	suffix := strings.TrimPrefix(path, oldPrefix)
	if suffix == "" {
		return newPrefix
	}
	if newPrefix == "/" {
		return suffix
	}
	return newPrefix + suffix
}

func cleanPath(p string) string {
	if p == "" || p == "." {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" {
		return "/"
	}
	return p
}
