package cli

import (
	"errors"
	"fmt"
	"os"

	"github.com/shxms/slate/internal/assets"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/pkg/config"
)

func openBootstrappedEngine(cfg config.Config) (*state.Engine, error) {
	if err := os.MkdirAll(cfg.SlateDir, 0700); err != nil {
		return nil, fmt.Errorf("creating slate dir: %w", err)
	}
	if err := ensureBootstrappedConfig(cfg); err != nil {
		return nil, err
	}

	engine, err := state.Open(cfg.DBPath())
	if err != nil {
		return nil, fmt.Errorf("opening database: %w", err)
	}
	if err := seedBootstrappedClaudeMD(engine); err != nil {
		engine.Close()
		return nil, fmt.Errorf("seeding CLAUDE.md: %w", err)
	}
	return engine, nil
}

func ensureBootstrappedConfig(cfg config.Config) error {
	if _, err := os.Stat(cfg.ConfigPath()); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("checking config: %w", err)
	}
	if err := cfg.Save(); err != nil {
		return fmt.Errorf("saving config: %w", err)
	}
	return nil
}

func seedBootstrappedClaudeMD(engine *state.Engine) error {
	if _, err := engine.Read(state.BaseWorkspaceID, "/mem/CLAUDE.md"); err == nil {
		return nil
	} else if !errors.Is(err, state.ErrNotFound) {
		return err
	}
	_, err := engine.Write(state.BaseWorkspaceID, "/mem/CLAUDE.md", assets.ClaudeMD)
	return err
}
