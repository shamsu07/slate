package subagent

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
)

const DefaultListRoot = "/mem/session"

var defaultStatusRoots = []string{
	"/mem/session/subagents",
	"/mem/session/workers",
}

type ListEntry struct {
	Workspace string `json:"workspace"`
	Path      string `json:"path"`
	ModTime   string `json:"mod_time,omitempty"`
	Status    Status `json:"status"`
}

type listedWorkspaceFile struct {
	Path    string
	ModTime string
}

func CollectListEntries(engine *state.Engine, workspace *vfs.VFS, root string) ([]ListEntry, error) {
	workspaceIDs, err := listWorkspaceIDs(engine, workspace.SessionID())
	if err != nil {
		return nil, err
	}

	roots := ListRoots(root)
	var entries []ListEntry
	for _, workspaceID := range workspaceIDs {
		current := workspace.WithSession(workspaceID)
		seen := map[string]bool{}
		for _, root := range roots {
			files, err := listWorkspaceFiles(current, root)
			if err != nil {
				return nil, fmt.Errorf("listing %s in workspace %s: %w", root, workspaceID, err)
			}
			for _, file := range files {
				if seen[file.Path] {
					continue
				}
				seen[file.Path] = true

				include, err := workspaceOwnsFile(engine, workspaceID, file.Path)
				if err != nil {
					return nil, fmt.Errorf("resolving %s in workspace %s: %w", file.Path, workspaceID, err)
				}
				if !include {
					continue
				}

				data, err := current.Read(file.Path)
				if err != nil {
					if errors.Is(err, state.ErrNotFound) {
						continue
					}
					return nil, fmt.Errorf("reading %s in workspace %s: %w", file.Path, workspaceID, err)
				}

				status := Parse(file.Path, data)
				if !status.KnownStatus {
					continue
				}
				entries = append(entries, ListEntry{
					Workspace: workspaceID,
					Path:      file.Path,
					ModTime:   file.ModTime,
					Status:    status,
				})
			}
		}
	}

	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Workspace == entries[j].Workspace {
			return entries[i].Path < entries[j].Path
		}
		return entries[i].Workspace < entries[j].Workspace
	})
	return entries, nil
}

func NormalizeListRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return DefaultListRoot
	}
	if root[0] != '/' {
		root = "/" + root
	}
	return path.Clean(root)
}

func ListRoots(root string) []string {
	root = NormalizeListRoot(root)
	if root != DefaultListRoot {
		return []string{root}
	}
	return append([]string(nil), defaultStatusRoots...)
}

func listWorkspaceIDs(engine *state.Engine, currentWorkspace string) ([]string, error) {
	if currentWorkspace != state.BaseWorkspaceID {
		return []string{currentWorkspace}, nil
	}

	workspaces, err := engine.ListWorkspaces()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(workspaces))
	for _, workspace := range workspaces {
		ids = append(ids, workspace.ID)
	}
	return ids, nil
}

func workspaceOwnsFile(engine *state.Engine, workspaceID, filePath string) (bool, error) {
	commit, err := engine.LatestCommitForPath(workspaceID, filePath)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if workspaceID == state.BaseWorkspaceID {
		return true, nil
	}
	return commit.SessionID == workspaceID, nil
}

func listWorkspaceFiles(workspace *vfs.VFS, root string) ([]listedWorkspaceFile, error) {
	root = NormalizeListRoot(root)
	meta, err := workspace.Stat(root)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}

	if !workspace.IsDir(root) {
		return []listedWorkspaceFile{{Path: root, ModTime: meta.ModTime}}, nil
	}

	queue := []string{root}
	var files []listedWorkspaceFile
	for len(queue) > 0 {
		dir := queue[0]
		queue = queue[1:]

		entries, err := workspace.List(dir)
		if err != nil {
			if errors.Is(err, state.ErrNotFound) {
				continue
			}
			return nil, err
		}
		for _, entry := range entries {
			child := path.Join(dir, entry.Name)
			if entry.IsDir {
				queue = append(queue, child)
				continue
			}
			files = append(files, listedWorkspaceFile{Path: child, ModTime: entry.ModTime})
		}
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})
	return files, nil
}
