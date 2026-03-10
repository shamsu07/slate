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
	bootstrapTask         string
)

var bootstrapCmd = &cobra.Command{
	Use:   "bootstrap",
	Short: "Print small instruction snippets for agents using Slate",
}

var bootstrapSubagentCmd = &cobra.Command{
	Use:   "subagent",
	Short: "Print a concise Slate bootstrap snippet for a delegated agent",
	Example: strings.Join([]string{
		"  slate bootstrap subagent --progress /mem/session/subagents/worker-1.md --context /mem/session/plan.md",
		"  slate --workspace worker-1 bootstrap subagent --task \"investigate status output\"",
	}, "\n"),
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
		body.WriteString("- if status shows direct_cli_available=true, you can keep using slate ls/read/write on /mem/..., /mnt/..., and /sys/... even when running=false and reachable=false\n")
		fmt.Fprintf(&body, "- %s ls /mem\n", slateCmd)
		fmt.Fprintf(&body, "- %s ls /mnt\n", slateCmd)
		if usesBareSlateInvocation() {
			body.WriteString("- if `slate` is not on PATH, replace it below with the executable you used to start the daemon, for example `./bin/slate`\n")
		}
		body.WriteString("\nPath rules:\n")
		body.WriteString("- prefer the Slate CLI with /mem/... paths for writable context and /mnt/<name>/... for mounted API reads\n")
		body.WriteString("- inspect mount manifests, health, and cached node metadata under /sys/mounts/<name>/...\n")
		body.WriteString("- use ~/slate/mem/... only when the mount is available\n")
		body.WriteString("- a failed mount is non-fatal when mount_required is false in status output\n")
		body.WriteString("\nShared progress:\n")
		fmt.Fprintf(&body, "- write progress updates to %s\n", progressPath)
		fmt.Fprintf(&body, "- write final status to %s before you finish\n", progressPath)
		body.WriteString("- use a stable status line: status: pending|in_progress|blocked|complete\n")
		body.WriteString("- keep status files under /mem/session/subagents or /mem/session/workers so coordinators can rediscover them with `slate subagent list --json`\n")
		if len(bootstrapContextPaths) > 0 {
			body.WriteString("\nRead these context files first:\n")
			for _, path := range bootstrapContextPaths {
				fmt.Fprintf(&body, "- %s read %s\n", slateCmd, path)
			}
		}
		body.WriteString("\nUseful commands:\n")
		fmt.Fprintf(&body, "- %s ls /mem\n", slateCmd)
		fmt.Fprintf(&body, "- %s ls /mnt\n", slateCmd)
		fmt.Fprintf(&body, "- %s stat /mem/CLAUDE.md\n", slateCmd)
		fmt.Fprintf(&body, "- %s read %s\n", slateCmd, progressPath)
		fmt.Fprintf(&body, "- %s history %s --json\n", slateCmd, progressPath)
		fmt.Fprintf(&body, "- cat <<'EOF' | %s write %s\n", slateCmd, progressPath)
		body.WriteString("status: in_progress\n")
		body.WriteString("updated_at: <RFC3339 timestamp>\n")
		taskText := bootstrapTaskText(bootstrapTask)
		fmt.Fprintf(&body, "task: %s\n", taskText)
		fmt.Fprintf(&body, "summary: working on %s\n", taskText)
		body.WriteString("result_path: /mem/session/results/<name>.md\n")
		body.WriteString("EOF\n")
		body.WriteString("- coordinators in base can pull a worker result without switching workspaces\n")
		fmt.Fprintf(&body, "- %s subagent result %s\n", slateCmd, progressPath)
		body.WriteString("\nCLI first:\n")
		body.WriteString("- stay on the Slate CLI unless your caller is HTTP-only\n")
		fmt.Fprintf(&body, "- if you are HTTP-only, the local API is %s/_api/v1\n", apiURL)
		body.WriteString("\nIf /mem/CLAUDE.md exists in this workspace, read it before making changes.\n")

		_, err = fmt.Fprint(cmd.OutOrStdout(), body.String())
		return err
	},
}

func init() {
	bootstrapSubagentCmd.Flags().StringVar(&bootstrapProgressPath, "progress", "/mem/session/subagents/progress.md", "Slate path where the subagent should write progress")
	bootstrapSubagentCmd.Flags().StringSliceVar(&bootstrapContextPaths, "context", nil, "Slate paths the subagent should read before working")
	bootstrapSubagentCmd.Flags().StringVar(&bootstrapTask, "task", "", "Task description to embed in the generated progress template")
	bootstrapCmd.AddCommand(bootstrapSubagentCmd)
}

func bootstrapTaskText(task string) string {
	fields := strings.Fields(task)
	if len(fields) == 0 {
		return "<task>"
	}
	return strings.Join(fields, " ")
}
