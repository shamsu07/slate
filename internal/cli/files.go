package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"

	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
	"github.com/spf13/cobra"
)

const maxCLIWriteBytes = 8 << 20

var writeFromStdin bool

var lsCmd = &cobra.Command{
	Use:   "ls [path]",
	Short: "List files in the Slate workspace without requiring a mount",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		path := "/"
		if len(args) == 1 {
			path = args[0]
		}

		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		entries, err := workspace.List(path)
		if err != nil {
			return fmt.Errorf("listing %s: %w", path, err)
		}
		for _, entry := range entries {
			name := entry.Name
			if entry.IsDir {
				name += "/"
			}
			fmt.Fprintln(cmd.OutOrStdout(), name)
		}
		return nil
	},
}

var readCmd = &cobra.Command{
	Use:     "read <path>",
	Aliases: []string{"cat"},
	Short:   "Read a Slate file without requiring a mount",
	Args:    cobra.ExactArgs(1),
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
		if pathState, err := workspace.PathState(args[0]); err == nil {
			emitInteractivePathWarning(cmd, pathState)
		}
		_, err = cmd.OutOrStdout().Write(data)
		return err
	},
}

var writeCmd = &cobra.Command{
	Use:   "write <path> [content]",
	Short: "Write a Slate file without requiring a mount",
	Args:  cobra.RangeArgs(1, 2),
	RunE: func(cmd *cobra.Command, args []string) error {
		if writeFromStdin && len(args) == 2 {
			return fmt.Errorf("use either an inline content argument or --stdin")
		}

		var data []byte
		input := cmd.InOrStdin()
		switch {
		case writeFromStdin:
			body, err := readCLIWriteInput(input)
			if err != nil {
				return err
			}
			data = body
		case len(args) == 2:
			data = []byte(args[1])
		case shouldAutoReadStdin(input):
			body, ok, err := maybeReadCLIWriteInput(input)
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("missing content; provide a value argument or pipe stdin")
			}
			data = body
		default:
			return fmt.Errorf("missing content; provide a value argument or pipe stdin")
		}

		cfg, err := config.Load(cfgSlateDir)
		if err != nil {
			return fmt.Errorf("loading config: %w", err)
		}
		engine, workspace, err := openWorkspace(cfg)
		if err != nil {
			return err
		}
		defer engine.Close()

		if err := workspace.Write(args[0], data); err != nil {
			return fmt.Errorf("writing %s: %w", args[0], err)
		}
		return nil
	},
}

var rmCmd = &cobra.Command{
	Use:     "rm <path>",
	Aliases: []string{"delete"},
	Short:   "Delete a Slate file without requiring a mount",
	Args:    cobra.ExactArgs(1),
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

		if err := workspace.Delete(args[0]); err != nil {
			return fmt.Errorf("deleting %s: %w", args[0], err)
		}
		return nil
	},
}

func init() {
	writeCmd.Flags().BoolVar(&writeFromStdin, "stdin", false, "read file content from stdin explicitly (optional when stdin is piped)")
}

func openWorkspace(cfg config.Config) (*state.Engine, *vfs.VFS, error) {
	workspaceID := state.NormalizeWorkspaceID(cfgWorkspace)
	if err := state.ValidateWorkspaceID(workspaceID); err != nil {
		return nil, nil, err
	}
	engine, err := openBootstrappedEngine(cfg)
	if err != nil {
		return nil, nil, err
	}
	mem := memory.New(engine)
	workspace := vfs.New(engine, workspaceID, map[string]provider.Provider{
		mem.Prefix(): mem,
	})
	return engine, workspace, nil
}

func shouldAutoReadStdin(r io.Reader) bool {
	if f, ok := r.(*os.File); ok {
		info, err := f.Stat()
		if err != nil {
			return false
		}
		return info.Mode()&os.ModeCharDevice == 0
	}
	return true
}

func maybeReadCLIWriteInput(r io.Reader) ([]byte, bool, error) {
	reader := bufio.NewReader(io.LimitReader(r, maxCLIWriteBytes+1))
	if _, err := reader.Peek(1); err != nil {
		if err == io.EOF {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("reading stdin: %w", err)
	}

	body, err := io.ReadAll(reader)
	if err != nil {
		return nil, false, fmt.Errorf("reading stdin: %w", err)
	}
	if len(body) > maxCLIWriteBytes {
		return nil, false, fmt.Errorf("stdin content exceeds %d bytes", maxCLIWriteBytes)
	}
	return body, true, nil
}

func readCLIWriteInput(r io.Reader) ([]byte, error) {
	body, _, err := maybeReadCLIWriteInput(r)
	if err != nil {
		return nil, err
	}
	return body, nil
}
