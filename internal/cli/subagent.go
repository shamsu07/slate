package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shxms/slate/internal/subagent"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	subagentStatusJSON bool
	subagentListJSON   bool
	subagentListRoot   string
	subagentResultJSON bool
	subagentResultFrom string
)

var subagentCmd = &cobra.Command{
	Use:   "subagent",
	Short: "Inspect delegated-agent state stored in Slate",
	Long: strings.TrimSpace(`
Slate coordinators conventionally track delegated-agent progress in normal files under
/mem/session/subagents or /mem/session/workers.

Recognized fields are key:value lines such as:
- status: pending|in_progress|blocked|complete
- task:
- summary:
- result_path:
- updated_at:

Use slate bootstrap subagent to print a ready-to-copy progress template.
Use slate subagent result to read a worker result file from the owning workspace.
`),
	Example: strings.Join([]string{
		"  slate bootstrap subagent --progress /mem/session/subagents/worker-1.md",
		"  slate subagent list --json",
		"  slate subagent status /mem/session/subagents/worker-1.md",
		"  slate subagent result /mem/session/subagents/worker-1.md",
	}, "\n"),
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

		entries, err := subagent.CollectListEntries(engine, workspace, subagentListRoot)
		if err != nil {
			return err
		}
		if subagentListJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"root":    subagent.NormalizeListRoot(subagentListRoot),
				"roots":   subagent.ListRoots(subagentListRoot),
				"entries": entries,
			})
		}
		if len(entries) == 0 {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "No subagent status files found under %s\n", strings.Join(subagent.ListRoots(subagentListRoot), ", "))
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

var subagentResultCmd = &cobra.Command{
	Use:   "result <status-path>",
	Short: "Read a delegated agent result file without manually switching workspaces",
	Long:  "Resolve one subagent status file, follow its result_path, and read the result content from the owning workspace. In base, Slate auto-discovers the owning workspace when the status path is unique.",
	Example: strings.Join([]string{
		"  slate subagent result /mem/session/subagents/worker-1.md",
		"  slate subagent result --from-workspace worker-1 /mem/session/subagents/worker-1.md",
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

		result, err := subagent.ReadResult(engine, workspace, args[0], subagentResultFrom)
		if err != nil {
			return err
		}

		if subagentResultJSON {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{
				"workspace":   result.Workspace,
				"status_path": result.StatusPath,
				"result_path": result.ResultPath,
				"status":      result.Status,
				"content":     string(result.Content),
			})
		}

		_, err = cmd.OutOrStdout().Write(result.Content)
		return err
	},
}

func init() {
	subagentStatusCmd.Flags().BoolVar(&subagentStatusJSON, "json", false, "print machine-readable JSON subagent status")
	subagentListCmd.Flags().BoolVar(&subagentListJSON, "json", false, "print machine-readable JSON subagent listings")
	subagentListCmd.Flags().StringVar(&subagentListRoot, "root", subagent.DefaultListRoot, "Slate root path to scan; the default /mem/session expands to the canonical subagent status roots")
	subagentResultCmd.Flags().BoolVar(&subagentResultJSON, "json", false, "print machine-readable JSON result metadata and content")
	subagentResultCmd.Flags().StringVar(&subagentResultFrom, "from-workspace", "", "workspace that owns the status file when resolving results from base")
	subagentCmd.AddCommand(subagentListCmd)
	subagentCmd.AddCommand(subagentStatusCmd)
	subagentCmd.AddCommand(subagentResultCmd)
}
