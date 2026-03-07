package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/subagent"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

const defaultSubagentListRoot = "/mem/session"

var (
	subagentStatusJSON bool
	subagentListJSON   bool
	subagentListRoot   string
)

var defaultSubagentStatusRoots = []string{
	"/mem/session/subagents",
	"/mem/session/workers",
}

var subagentCmd = &cobra.Command{
	Use:   "subagent",
	Short: "Inspect delegated-agent state stored in Slate",
}

var subagentStatusCmd = &cobra.Command{
	Use:   "status <path>",
	Short: "Parse a subagent status file using the shared key:value convention",
	Example: strings.Join([]string{
		"  slate subagent status /mem/session/subagents/worker-1.md",
		"  slate --workspace worker-1 subagent status --json /mem/session/subagents/current.md",
	}, "\n"),
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		data, err := workspace.Read(args[0])
		if err != nil {
			return fmt.Errorf("reading %s: %w", args[0], err)
		}
		status := subagent.Parse(args[0], data)
		if subagentStatusJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace": workspace.SessionID(),
				"status":    status,
			})
		}
		fmt.Fprintf(cmd.OutOrStdout(), "workspace=%s path=%s parsed=%t status=%s complete=%t\n",
			workspace.SessionID(), status.Path, status.Parsed, status.Status, status.IsComplete)
		if status.Task != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "task=%s\n", status.Task)
		}
		if status.Summary != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "summary=%s\n", status.Summary)
		}
		if status.ResultPath != "" {
			fmt.Fprintf(cmd.OutOrStdout(), "result_path=%s\n", status.ResultPath)
		}
		return nil
	},
}

type subagentListEntry struct {
	Workspace string          `json:"workspace"`
	Path      string          `json:"path"`
	ModTime   string          `json:"mod_time,omitempty"`
	Status    subagent.Status `json:"status"`
}

type listedWorkspaceFile struct {
	Path    string
	ModTime string
}

var subagentListCmd = &cobra.Command{
	Use:   "list",
	Short: "List explicit subagent status files across workspaces",
	Long:  "List explicit subagent status files across all known workspaces by default. Slate only scans the canonical status roots /mem/session/subagents and /mem/session/workers unless you override --root.",
	Example: strings.Join([]string{
		"  slate subagent list --json",
		"  slate --workspace worker-1 subagent list --json",
		"  slate subagent list --root /mem/session/subagents",
	}, "\n"),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		entries, err := collectSubagentListEntries(engine, workspace, subagentListRoot)
		if err != nil {
			return err
		}
		if subagentListJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"root":    normalizeSubagentListRoot(subagentListRoot),
				"roots":   subagentListRoots(subagentListRoot),
				"entries": entries,
			})
		}
		if len(entries) == 0 {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "No subagent status files found under %s\n", strings.Join(subagentListRoots(subagentListRoot), ", "))
			return err
		}
		for _, entry := range entries {
			fmt.Fprintf(cmd.OutOrStdout(), "workspace=%s path=%s parsed=%t status=%s complete=%t\n",
				entry.Workspace, entry.Path, entry.Status.Parsed, entry.Status.Status, entry.Status.IsComplete)
			if entry.Status.Task != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "task=%s\n", entry.Status.Task)
			}
			if entry.Status.Summary != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "summary=%s\n", entry.Status.Summary)
			}
			if entry.Status.ResultPath != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "result_path=%s\n", entry.Status.ResultPath)
			}
		}
		return nil
	},
}

func init() {
	subagentStatusCmd.Flags().BoolVar(&subagentStatusJSON, "json", false, "print machine-readable JSON subagent status")
	subagentListCmd.Flags().BoolVar(&subagentListJSON, "json", false, "print machine-readable JSON subagent listings")
	subagentListCmd.Flags().StringVar(&subagentListRoot, "root", defaultSubagentListRoot, "Slate root path to scan; the default /mem/session expands to the canonical subagent status roots")
	subagentCmd.AddCommand(subagentListCmd)
	subagentCmd.AddCommand(subagentStatusCmd)
}

func collectSubagentListEntries(engine *state.Engine, workspace *vfs.VFS, root string) ([]subagentListEntry, error) {
	workspaceIDs, err := subagentListWorkspaceIDs(engine, workspace.SessionID())
	if err != nil {
		return nil, err
	}

	roots := subagentListRoots(root)
	var entries []subagentListEntry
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

				status := subagent.Parse(file.Path, data)
				if !status.KnownStatus {
					continue
				}
				entries = append(entries, subagentListEntry{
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

func subagentListWorkspaceIDs(engine *state.Engine, currentWorkspace string) ([]string, error) {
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
	root = normalizeSubagentListRoot(root)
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

func normalizeSubagentListRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return defaultSubagentListRoot
	}
	if root[0] != '/' {
		root = "/" + root
	}
	return path.Clean(root)
}

func subagentListRoots(root string) []string {
	root = normalizeSubagentListRoot(root)
	if root != defaultSubagentListRoot {
		return []string{root}
	}
	return append([]string(nil), defaultSubagentStatusRoots...)
}
