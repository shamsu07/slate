package memory

import (
	"path"

	"github.com/shxms/slate/internal/state"
)

type Provider struct {
	engine *state.Engine
	prefix string
}

func New(engine *state.Engine) *Provider {
	return &Provider{engine: engine, prefix: "mem"}
}

func (p *Provider) Prefix() string { return p.prefix }

func (p *Provider) fullPath(relPath string) string {
	return "/" + path.Join(p.prefix, relPath)
}

func (p *Provider) Stat(sessionID, relPath string) (*state.FileMeta, error) {
	return p.engine.Stat(sessionID, p.fullPath(relPath))
}

func (p *Provider) List(sessionID, dirPath string) ([]state.DirEntry, error) {
	return p.engine.List(sessionID, p.fullPath(dirPath))
}

func (p *Provider) Read(sessionID, relPath string) ([]byte, error) {
	return p.engine.Read(sessionID, p.fullPath(relPath))
}

func (p *Provider) Write(sessionID, relPath string, data []byte) (state.CommitID, error) {
	return p.engine.Write(sessionID, p.fullPath(relPath), data)
}

func (p *Provider) Delete(sessionID, relPath string) (state.CommitID, error) {
	return p.engine.Delete(sessionID, p.fullPath(relPath))
}
