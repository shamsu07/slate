package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/shxms/slate/internal/mountapi"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

var (
	mountFilePath string
	mountJSON     bool
	mountReplace  bool
)

var mountCmd = &cobra.Command{
	Use:   "mount",
	Short: "Manage mounted API manifests",
}

var mountAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add one mount manifest from a JSON file",
	RunE: func(cmd *cobra.Command, args []string) error {
		if strings.TrimSpace(mountFilePath) == "" {
			return fmt.Errorf("--file is required")
		}
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, err := openBootstrappedEngine(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		manifest, err := mountapi.LoadPath(mountFilePath)
		if err != nil {
			return err
		}
		if _, err := mountapi.Load(cfg, manifest.Name); err == nil && !mountReplace {
			return fmt.Errorf("mount %q already exists; use --replace to overwrite", manifest.Name)
		}
		if mountReplace {
			if err := mountapi.ClearState(engine, manifest.Name); err != nil {
				return fmt.Errorf("clearing cached mount state: %w", err)
			}
		}
		if err := mountapi.Save(cfg, manifest); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Saved mount %s\n", manifest.Name)
		return nil
	},
}

var mountListCmd = &cobra.Command{
	Use:   "list",
	Short: "List mount manifests",
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		manifests, err := mountapi.LoadAll(cfg)
		if err != nil {
			return err
		}
		if mountJSON {
			data, err := json.MarshalIndent(manifests, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return err
		}
		if len(manifests) == 0 {
			fmt.Fprintln(cmd.OutOrStdout(), "No mounts configured")
			return nil
		}
		for _, manifest := range manifests {
			fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\n", manifest.Name, manifest.Kind, manifest.BaseURL)
		}
		return nil
	},
}

var mountInspectCmd = &cobra.Command{
	Use:   "inspect <name>",
	Short: "Inspect one mount manifest and its current health",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		manifest, err := mountapi.Load(cfg, args[0])
		if err != nil {
			return err
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		summaryPath := "/sys/mounts/" + args[0] + "/summary.md"
		healthPath := "/sys/mounts/" + args[0] + "/health.json"
		summary, _ := workspace.Read(summaryPath)
		health, _ := workspace.Read(healthPath)

		if mountJSON {
			payload := map[string]any{"manifest": manifest}
			if len(health) > 0 {
				var decoded any
				if err := json.Unmarshal(health, &decoded); err == nil {
					payload["health"] = decoded
				}
			}
			data, err := json.MarshalIndent(payload, "", "  ")
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), string(data))
			return err
		}
		if len(summary) > 0 {
			if _, err := cmd.OutOrStdout().Write(summary); err != nil {
				return err
			}
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "Mount: %s\nBase URL: %s\n", manifest.Name, manifest.BaseURL)
		}
		if len(health) > 0 {
			fmt.Fprintln(cmd.OutOrStdout())
			_, err = cmd.OutOrStdout().Write(health)
			return err
		}
		return nil
	},
}

var mountRemoveCmd = &cobra.Command{
	Use:   "rm <name>",
	Short: "Remove one mount manifest",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, err := openBootstrappedEngine(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()
		if err := mountapi.ClearState(engine, args[0]); err != nil {
			return fmt.Errorf("clearing cached mount state: %w", err)
		}
		if err := mountapi.Delete(cfg, args[0]); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Removed mount %s\n", args[0])
		return nil
	},
}

var mountRefreshCmd = &cobra.Command{
	Use:   "refresh <name> [path]",
	Short: "Refresh one materialized mount node",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, err := openBootstrappedEngine(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		registry, err := mountapi.NewRegistry(cfg, engine)
		if err != nil {
			return err
		}
		target := ""
		if len(args) == 2 {
			target = normalizeRefreshTarget(args[1], args[0])
		}
		if err := registry.Refresh(cfgWorkspace, args[0], target); err != nil {
			return err
		}
		if target == "" {
			fmt.Fprintf(cmd.OutOrStdout(), "Refreshed mount %s\n", args[0])
		} else {
			fmt.Fprintf(cmd.OutOrStdout(), "Refreshed mount %s path %s\n", args[0], target)
		}
		return nil
	},
}

func init() {
	mountAddCmd.Flags().StringVarP(&mountFilePath, "file", "f", "", "path to a mount manifest JSON file")
	mountAddCmd.Flags().BoolVar(&mountReplace, "replace", false, "replace an existing mount with the same name")
	mountListCmd.Flags().BoolVar(&mountJSON, "json", false, "print machine-readable JSON")
	mountInspectCmd.Flags().BoolVar(&mountJSON, "json", false, "print machine-readable JSON")

	mountCmd.AddCommand(mountAddCmd)
	mountCmd.AddCommand(mountListCmd)
	mountCmd.AddCommand(mountInspectCmd)
	mountCmd.AddCommand(mountRefreshCmd)
	mountCmd.AddCommand(mountRemoveCmd)
}

func normalizeRefreshTarget(rawPath, mountName string) string {
	rawPath = strings.TrimSpace(rawPath)
	rawPath = strings.TrimPrefix(rawPath, "/mnt/"+mountName+"/")
	rawPath = strings.TrimPrefix(rawPath, "/mnt/"+mountName)
	rawPath = strings.TrimPrefix(rawPath, mountName+"/")
	return strings.Trim(rawPath, "/")
}
