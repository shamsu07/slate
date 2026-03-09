package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var statJSON bool

var statCmd = &cobra.Command{
	Use:   "stat <path>",
	Short: "Show CLI-first file state, including current versus latest visible revision",
	Long: `Show the current effective file revision for this workspace, the latest visible
revision across this workspace and base, and whether a workspace-local revision is
hiding a newer base commit.`,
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

		pathState, err := workspace.PathState(args[0])
		if err != nil {
			return fmt.Errorf("stating %s: %w", args[0], err)
		}

		if statJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace":  workspace.SessionID(),
				"path_state": pathState,
			})
		}

		writePathState(cmd.OutOrStdout(), pathState)
		return nil
	},
}

func init() {
	statCmd.Flags().BoolVar(&statJSON, "json", false, "print machine-readable JSON file state")
}

func writePathState(w io.Writer, pathState state.PathState) {
	fmt.Fprintf(w, "workspace=%s path=%s exists=%t size=%d\n",
		pathState.Workspace, pathState.Path, pathState.Effective.Exists, pathState.Effective.Size)
	fmt.Fprintf(w, "effective_commit=%s source_workspace=%s op=%s mod_time=%s\n",
		shortCommitID(pathState.Effective.Commit.ID), pathState.Effective.Commit.SessionID, pathState.Effective.Commit.Op, pathState.Effective.Timestamp)
	fmt.Fprintf(w, "latest_visible_commit=%s source_workspace=%s op=%s timestamp=%s\n",
		shortCommitID(pathState.LatestVisible.Commit.ID), pathState.LatestVisible.Commit.SessionID, pathState.LatestVisible.Commit.Op, pathState.LatestVisible.Timestamp)
	if pathState.WorkspaceLatest != nil {
		fmt.Fprintf(w, "workspace_latest_commit=%s source_workspace=%s op=%s timestamp=%s\n",
			shortCommitID(pathState.WorkspaceLatest.Commit.ID), pathState.WorkspaceLatest.Commit.SessionID, pathState.WorkspaceLatest.Commit.Op, pathState.WorkspaceLatest.Timestamp)
	}
	if pathState.BaseLatest != nil {
		fmt.Fprintf(w, "base_latest_commit=%s source_workspace=%s op=%s timestamp=%s\n",
			shortCommitID(pathState.BaseLatest.Commit.ID), pathState.BaseLatest.Commit.SessionID, pathState.BaseLatest.Commit.Op, pathState.BaseLatest.Timestamp)
	}
	fmt.Fprintf(w, "shadowed=%t shadowing_newer_base=%t\n", pathState.Shadowed, pathState.ShadowingNewerBase)
	if pathState.Warning != "" {
		fmt.Fprintf(w, "warning=%s\n", pathState.Warning)
	}
}

func emitInteractivePathWarning(cmd *cobra.Command, pathState state.PathState) {
	if !pathState.ShadowingNewerBase || !isTTYWriter(cmd.ErrOrStderr()) {
		return
	}
	fmt.Fprintf(cmd.ErrOrStderr(),
		"WARN %s in workspace %s is using commit %s while newer base commit %s is also visible\n",
		pathState.Path,
		pathState.Workspace,
		shortCommitID(pathState.Effective.Commit.ID),
		shortCommitID(pathState.LatestVisible.Commit.ID),
	)
}

func shortCommitID(id string) string {
	if len(id) <= 12 {
		return id
	}
	return id[:12]
}

func isTTYWriter(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}
