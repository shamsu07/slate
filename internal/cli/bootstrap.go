package cli

import (
	"fmt"
	"strings"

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

		slateCmd := bootstrapSlateCommand(cfg.SlateDir)
		progressPath := bootstrapProgressPath
		if strings.TrimSpace(progressPath) == "" {
			progressPath = "/mem/session/subagents/progress.md"
		}

		var body strings.Builder
		body.WriteString("You are working in a project that uses Slate for shared state.\n\n")
		body.WriteString("Start here:\n")
		fmt.Fprintf(&body, "- %s status --json\n", slateCmd)
		fmt.Fprintf(&body, "- %s read /mem/CLAUDE.md\n", slateCmd)
		body.WriteString("\nPath rules:\n")
		body.WriteString("- use /mem/... with the Slate CLI or API\n")
		body.WriteString("- use ~/slate/mem/... only when the mount is available\n")
		body.WriteString("\nShared progress:\n")
		fmt.Fprintf(&body, "- write progress updates to %s\n", progressPath)
		fmt.Fprintf(&body, "- write final status to %s before you finish\n", progressPath)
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
		body.WriteString("working on <task>\n")
		body.WriteString("status: in_progress\n")
		body.WriteString("EOF\n")

		_, err = fmt.Fprint(cmd.OutOrStdout(), body.String())
		return err
	},
}

func init() {
	bootstrapSubagentCmd.Flags().StringVar(&bootstrapProgressPath, "progress", "/mem/session/subagents/progress.md", "Slate path where the subagent should write progress")
	bootstrapSubagentCmd.Flags().StringSliceVar(&bootstrapContextPaths, "context", nil, "Slate paths the subagent should read before working")
	bootstrapCmd.AddCommand(bootstrapSubagentCmd)
}

func bootstrapSlateCommand(slateDir string) string {
	if slateDir == "" {
		return "slate"
	}
	return fmt.Sprintf("slate --slate-dir %q", slateDir)
}
