package workspace

import (
	"github.com/shxms/slate/internal/mountapi"
	"github.com/shxms/slate/internal/provider"
	"github.com/shxms/slate/internal/provider/memory"
	"github.com/shxms/slate/internal/provider/mounted"
	"github.com/shxms/slate/internal/provider/system"
	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
)

func NewProviders(cfg config.Config, engine *state.Engine) (map[string]provider.Provider, error) {
	memProvider := memory.New(engine)
	registry, err := mountapi.NewRegistry(cfg, engine)
	if err != nil {
		return nil, err
	}
	mountedProvider := mounted.New(registry)
	systemProvider := system.New(registry)
	return map[string]provider.Provider{
		memProvider.Prefix():     memProvider,
		mountedProvider.Prefix(): mountedProvider,
		systemProvider.Prefix():  systemProvider,
	}, nil
}

func NewVFS(cfg config.Config, engine *state.Engine, sessionID string) (*vfs.VFS, error) {
	providers, err := NewProviders(cfg, engine)
	if err != nil {
		return nil, err
	}
	return vfs.New(engine, sessionID, providers), nil
}
