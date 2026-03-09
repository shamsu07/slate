package subagent

import (
	"errors"
	"fmt"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
)

type Result struct {
	Workspace  string `json:"workspace"`
	StatusPath string `json:"status_path"`
	ResultPath string `json:"result_path"`
	Status     Status `json:"status"`
	Content    []byte `json:"-"`
}

func ReadResult(engine *state.Engine, workspace *vfs.VFS, statusPath, sourceWorkspace string) (Result, error) {
	workspaceID, err := resolveStatusWorkspace(engine, workspace, statusPath, sourceWorkspace)
	if err != nil {
		return Result{}, err
	}

	current := workspace.WithSession(workspaceID)
	statusData, err := current.Read(statusPath)
	if err != nil {
		return Result{}, err
	}
	status := Parse(statusPath, statusData)
	if status.ResultPath == "" {
		return Result{}, fmt.Errorf("status file %s in workspace %s does not declare result_path", statusPath, workspaceID)
	}

	content, err := current.Read(status.ResultPath)
	if err != nil {
		return Result{}, err
	}
	return Result{
		Workspace:  workspaceID,
		StatusPath: statusPath,
		ResultPath: status.ResultPath,
		Status:     status,
		Content:    content,
	}, nil
}

func resolveStatusWorkspace(engine *state.Engine, workspace *vfs.VFS, statusPath, sourceWorkspace string) (string, error) {
	if sourceWorkspace != "" {
		workspaceID, err := state.NormalizeWorkspaceID(sourceWorkspace), state.ValidateWorkspaceID(sourceWorkspace)
		if err != nil {
			return "", err
		}
		owns, err := workspaceOwnsFile(engine, workspaceID, statusPath)
		if err != nil {
			return "", err
		}
		if !owns {
			return "", fmt.Errorf("status file %s is not owned by workspace %s", statusPath, workspaceID)
		}
		return workspaceID, nil
	}

	if workspace.SessionID() != state.BaseWorkspaceID {
		return workspace.SessionID(), nil
	}

	workspaces, err := engine.ListWorkspaces()
	if err != nil {
		return "", err
	}

	matches := make([]string, 0, 1)
	for _, candidate := range workspaces {
		owns, err := workspaceOwnsFile(engine, candidate.ID, statusPath)
		if err != nil {
			if errors.Is(err, state.ErrNotFound) {
				continue
			}
			return "", err
		}
		if owns {
			matches = append(matches, candidate.ID)
		}
	}

	switch len(matches) {
	case 0:
		return "", state.ErrNotFound
	case 1:
		return matches[0], nil
	default:
		return "", fmt.Errorf("status file %s is ambiguous across workspaces: %s", statusPath, joinWorkspaces(matches))
	}
}

func joinWorkspaces(workspaces []string) string {
	if len(workspaces) == 0 {
		return ""
	}
	out := workspaces[0]
	for i := 1; i < len(workspaces); i++ {
		out += ", " + workspaces[i]
	}
	return out
}
