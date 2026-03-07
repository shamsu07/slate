package cli

import (
	"fmt"
	"strings"

	"github.com/shxms/slate/internal/state"
)

func slateCommand(slateDir, workspaceID string) string {
	var parts []string
	parts = append(parts, "slate")
	if slateDir != "" {
		parts = append(parts, fmt.Sprintf("--slate-dir %q", slateDir))
	}
	if workspaceID != "" && workspaceID != state.BaseWorkspaceID {
		parts = append(parts, fmt.Sprintf("--workspace %s", workspaceID))
	}
	return strings.Join(parts, " ")
}
