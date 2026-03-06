package provider

import "github.com/shxms/slate/internal/state"

type Provider interface {
	Prefix() string
	Stat(sessionID, relPath string) (*state.FileMeta, error)
	List(sessionID, dirPath string) ([]state.DirEntry, error)
	Read(sessionID, relPath string) ([]byte, error)
	Write(sessionID, relPath string, data []byte) (state.CommitID, error)
	Delete(sessionID, relPath string) (state.CommitID, error)
}
