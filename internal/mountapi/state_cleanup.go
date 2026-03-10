package mountapi

import (
	"errors"
	"path"

	"github.com/shxms/slate/internal/state"
)

func ClearState(engine *state.Engine, mountName string) error {
	for _, root := range []string{
		mountedDirPath(mountName, ""),
		sysMountPath(mountName, ""),
	} {
		if err := clearTree(engine, root); err != nil {
			return err
		}
	}
	return nil
}

func clearTree(engine *state.Engine, target string) error {
	entries, err := engine.List(state.BaseWorkspaceID, target)
	if err != nil && !errors.Is(err, state.ErrNotFound) {
		return err
	}
	if err == nil {
		for _, entry := range entries {
			child := path.Join(target, entry.Name)
			if entry.IsDir {
				if err := clearTree(engine, child); err != nil {
					return err
				}
				continue
			}
			if _, err := engine.Delete(state.BaseWorkspaceID, child); err != nil && !errors.Is(err, state.ErrNotFound) {
				return err
			}
		}
	}
	if _, err := engine.Read(state.BaseWorkspaceID, target); err == nil {
		if _, err := engine.Delete(state.BaseWorkspaceID, target); err != nil && !errors.Is(err, state.ErrNotFound) {
			return err
		}
	}
	return nil
}
