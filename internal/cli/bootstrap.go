package cli

import (
	"fmt"
	"strings"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	bootstrapProgressPath string
	bootstrapContextPaths []string
)

var bootstrapCmd = &cobra.Command{
	Use:   "bootstrap",
	Short: "Print small instruction snippets for agents using Slate",
}

var bootstrapSubagentCmd = &cobra.Command{
	Use:   "subagent",
	Short: "Print a concise Slate bootstrap snippet for a delegated agent",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}

		workspaceID := state.NormalizeWorkspaceID(cfgWorkspace)
		if err := state.ValidateWorkspaceID(workspaceID); err != nil {
			return err
		}

		slateCmd := slateCommand(cfg.SlateDir, workspaceID)
		apiURL := preferredDaemonURL(cfg)
		progressPath := bootstrapProgressPath
		if strings.TrimSpace(progressPath) == "" {
			progressPath = "/mem/session/subagents/progress.md"
		}

		var body strings.Builder
		body.WriteString("You are working in a project that uses Slate for shared state.\n\n")
		body.WriteString("Start here:\n")
		fmt.Fprintf(&body, "- %s status --json\n", slateCmd)
		fmt.Fprintf(&body, "- %s ls /mem\n", slateCmd)
		body.WriteString("\nPath rules:\n")
		body.WriteString("- use /mem/... with the Slate CLI or API\n")
		body.WriteString("- use ~/slate/mem/... only when the mount is available\n")
		body.WriteString("- a failed mount is non-fatal when mount_required is false in status output\n")
		body.WriteString("\nShared progress:\n")
		fmt.Fprintf(&body, "- write progress updates to %s\n", progressPath)
		fmt.Fprintf(&body, "- write final status to %s before you finish\n", progressPath)
		body.WriteString("- use a stable status line: status: pending|in_progress|blocked|complete\n")
		if len(bootstrapContextPaths) > 0 {
			body.WriteString("\nRead these context files first:\n")
			for _, path := range bootstrapContextPaths {
				fmt.Fprintf(&body, "- %s read %s\n", slateCmd, path)
			}
		}
		body.WriteString("\nUseful commands:\n")
		fmt.Fprintf(&body, "- %s ls /mem\n", slateCmd)
		fmt.Fprintf(&body, "- %s read %s\n", slateCmd, progressPath)
		fmt.Fprintf(&body, "- cat <<'EOF' | %s write %s\n", slateCmd, progressPath)
		body.WriteString("status: in_progress\n")
		body.WriteString("updated_at: <RFC3339 timestamp>\n")
		body.WriteString("task: <task>\n")
		body.WriteString("summary: working on <task>\n")
		body.WriteString("result_path: /mem/session/results/<name>.md\n")
		body.WriteString("EOF\n")
		body.WriteString("\nOptional exec action via the local API:\n")
		fmt.Fprintf(&body, "- curl -X POST %s/_api/v1/actions/exec \\\n", apiURL)
		body.WriteString("    -H 'Content-Type: application/json' \\\n")
		body.WriteString("    -d '{\"command\":\"go\",\"args\":[\"test\",\"./...\"]}'\n")
		body.WriteString("\nIf /mem/CLAUDE.md exists in this workspace, read it before making changes.\n")

		_, err = fmt.Fprint(cmd.OutOrStdout(), body.String())
		return err
	},
}

func init() {
	bootstrapSubagentCmd.Flags().StringVar(&bootstrapProgressPath, "progress", "/mem/session/subagents/progress.md", "Slate path where the subagent should write progress")
	bootstrapSubagentCmd.Flags().StringSliceVar(&bootstrapContextPaths, "context", nil, "Slate paths the subagent should read before working")
	bootstrapCmd.AddCommand(bootstrapSubagentCmd)
}
