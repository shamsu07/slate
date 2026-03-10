package state

import (
	"crypto/sha256"
	"fmt"
	"time"
)

type CommitID = string

type Commit struct {
	ID        CommitID
	ParentID  string
	SessionID string
	Path      string
	Op        string
	Timestamp string
}

type FileMeta struct {
	Path      string
	Size      int64
	CreatedAt string
	ModTime   string
	CommitID  CommitID
}

type DirEntry struct {
	Name    string
	IsDir   bool
	Size    int64
	ModTime string
}

func computeCommitID(sessionID, parentID, path, op string, contentHash []byte, ts time.Time) CommitID {
	h := sha256.New()
	h.Write([]byte(sessionID))
	h.Write([]byte(parentID))
	h.Write([]byte(path))
	h.Write([]byte(op))
	h.Write(contentHash)
	h.Write([]byte(ts.Format(time.RFC3339Nano)))
	return fmt.Sprintf("%x", h.Sum(nil))
}

func hashContent(data []byte) []byte {
	h := sha256.Sum256(data)
	return h[:]
}
