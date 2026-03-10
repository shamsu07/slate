package webdav

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/shxms/slate/internal/state"
	"github.com/shxms/slate/internal/transport/api"
	"github.com/shxms/slate/internal/vfs"
	"github.com/shxms/slate/pkg/config"
	"golang.org/x/net/webdav"
)

type Transport struct {
	vfs    *vfs.VFS
	engine *state.Engine
	cfg    config.Config
	addr   string
	server *http.Server
	logger *slog.Logger

	mu       sync.Mutex
	listener net.Listener
	ready    chan string
}

func New(v *vfs.VFS, e *state.Engine, cfg config.Config, addr string) *Transport {
	return &Transport{
		vfs:    v,
		engine: e,
		cfg:    cfg,
		addr:   addr,
		ready:  make(chan string, 1),
		logger: slog.Default(),
	}
}

// Ready returns a channel that receives the actual listen address once the server is bound.
func (t *Transport) Ready() <-chan string {
	return t.ready
}

func (t *Transport) Serve(ctx context.Context) error {
	wdFS := &webdavFS{vfs: t.vfs}
	wdHandler := &webdav.Handler{
		FileSystem: wdFS,
		LockSystem: webdav.NewMemLS(),
		Logger: func(r *http.Request, err error) {
			if err != nil {
				t.logger.Error("webdav request error", "method", r.Method, "path", r.URL.Path, "error", err)
			}
		},
	}

	apiHandler := api.NewWithDependencies(t.vfs, t.engine, t.cfg, nil, t.logger)
	mux := http.NewServeMux()
	mux.Handle("/_api/", apiHandler)
	mux.Handle("/", wdHandler)

	t.server = &http.Server{
		Handler:      t.loopbackGuard(mux),
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
	}

	ln, err := net.Listen("tcp", t.addr)
	if err != nil {
		if isAddrInUse(err) {
			return fmt.Errorf("port %s already in use — try --port to use a different port: %w", t.addr, err)
		}
		return fmt.Errorf("listen %s: %w", t.addr, err)
	}
	t.mu.Lock()
	t.listener = ln
	t.mu.Unlock()

	listenAddr := ln.Addr().String()
	select {
	case t.ready <- listenAddr:
	default:
	}

	go func() {
		<-ctx.Done()
		t.Stop()
	}()

	t.logger.Info("webdav listening", "addr", listenAddr)
	fmt.Printf("WebDAV server listening on http://%s\n", listenAddr)
	if err := t.server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (t *Transport) Stop() error {
	if t.server != nil {
		t.logger.Info("webdav shutdown requested")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return t.server.Shutdown(ctx)
	}
	return nil
}

func (t *Transport) Addr() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.listener != nil {
		return t.listener.Addr().String()
	}
	return t.addr
}

func (t *Transport) loopbackGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedLoopbackHost(r.Host) {
			t.logger.Warn("rejected non-loopback host", "host", r.Host, "path", r.URL.Path)
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if !isAllowedLoopbackOrigin(r.Header.Get("Origin")) {
			t.logger.Warn("rejected non-loopback origin", "origin", r.Header.Get("Origin"), "path", r.URL.Path)
			http.Error(w, "forbidden origin", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isAllowedLoopbackOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return isAllowedLoopbackHost(parsed.Host)
}

func isAllowedLoopbackHost(raw string) bool {
	host := strings.TrimSpace(raw)
	if host == "" {
		return false
	}
	if strings.HasPrefix(host, "[") && strings.Contains(host, "]") {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		}
	} else if strings.Count(host, ":") == 1 {
		if parsedHost, _, err := net.SplitHostPort(host); err == nil {
			host = parsedHost
		}
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// webdavFS implements webdav.FileSystem
type webdavFS struct {
	vfs *vfs.VFS
}

func (wfs *webdavFS) Mkdir(ctx context.Context, name string, perm os.FileMode) error {
	name = normPath(name)
	if name == "/" || wfs.vfs.IsDir(name) {
		return nil
	}
	if _, err := wfs.vfs.Stat(name); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, state.ErrNotFound) {
		return err
	}
	if err := wfs.vfs.ValidateWorkspacePath(name); err != nil {
		return err
	}
	parent := normPath(path.Dir(name))
	if parent != "/" && !wfs.vfs.IsDir(parent) {
		return os.ErrNotExist
	}
	return webdav.ErrNotImplemented
}

func (wfs *webdavFS) OpenFile(ctx context.Context, name string, flag int, perm os.FileMode) (webdav.File, error) {
	name = normPath(name)

	isDir := wfs.vfs.IsDir(name)

	if flag&os.O_CREATE != 0 && !isDir {
		// Create or overwrite: we'll buffer writes
		return &webdavFile{
			vfs:     wfs.vfs,
			name:    name,
			isDir:   false,
			buf:     nil,
			wrFlag:  true,
			created: true,
			modTime: time.Now().UTC(),
		}, nil
	}

	if isDir {
		modTime := time.Unix(0, 0).UTC()
		if meta, err := wfs.vfs.Stat(name); err == nil {
			modTime = parseModTime(meta.ModTime)
		}
		return &webdavFile{
			vfs:     wfs.vfs,
			name:    name,
			isDir:   true,
			modTime: modTime,
		}, nil
	}

	data, err := wfs.vfs.Read(name)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			if flag&os.O_CREATE != 0 {
				return &webdavFile{
					vfs:     wfs.vfs,
					name:    name,
					wrFlag:  true,
					created: true,
					modTime: time.Now().UTC(),
				}, nil
			}
			return nil, os.ErrNotExist
		}
		return nil, err
	}

	modTime := time.Unix(0, 0).UTC()
	if meta, err := wfs.vfs.Stat(name); err == nil {
		modTime = parseModTime(meta.ModTime)
	}

	writable := flag&(os.O_WRONLY|os.O_RDWR|os.O_TRUNC) != 0
	if flag&os.O_TRUNC != 0 {
		data = nil
	}

	return &webdavFile{
		vfs:     wfs.vfs,
		name:    name,
		buf:     data,
		wrFlag:  writable,
		modTime: modTime,
	}, nil
}

func (wfs *webdavFS) RemoveAll(ctx context.Context, name string) error {
	name = normPath(name)
	return wfs.vfs.DeleteAll(name)
}

func (wfs *webdavFS) Rename(ctx context.Context, oldName, newName string) error {
	oldName = normPath(oldName)
	newName = normPath(newName)
	return wfs.vfs.Rename(oldName, newName)
}

func (wfs *webdavFS) Stat(ctx context.Context, name string) (os.FileInfo, error) {
	name = normPath(name)
	meta, err := wfs.vfs.Stat(name)
	if err != nil {
		if errors.Is(err, state.ErrNotFound) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return &fileInfo{
		name:    baseName(name),
		size:    meta.Size,
		isDir:   wfs.vfs.IsDir(name),
		modTime: parseModTime(meta.ModTime),
	}, nil
}

// webdavFile implements webdav.File
type webdavFile struct {
	vfs     *vfs.VFS
	name    string
	isDir   bool
	buf     []byte
	off     int64
	wrFlag  bool
	dirty   bool
	created bool
	modTime time.Time
}

func (f *webdavFile) Close() error {
	if f.wrFlag && (f.dirty || f.created) {
		data := f.buf
		if data == nil {
			data = []byte{}
		}
		return f.vfs.Write(f.name, data)
	}
	return nil
}

func (f *webdavFile) Read(p []byte) (int, error) {
	if f.isDir {
		return 0, fmt.Errorf("is a directory")
	}
	if f.buf == nil {
		return 0, io.EOF
	}
	if f.off >= int64(len(f.buf)) {
		return 0, io.EOF
	}
	n := copy(p, f.buf[f.off:])
	f.off += int64(n)
	return n, nil
}

func (f *webdavFile) Seek(offset int64, whence int) (int64, error) {
	var abs int64
	switch whence {
	case io.SeekStart:
		abs = offset
	case io.SeekCurrent:
		abs = f.off + offset
	case io.SeekEnd:
		abs = int64(len(f.buf)) + offset
	}
	if abs < 0 {
		return 0, fmt.Errorf("negative seek position")
	}
	f.off = abs
	return abs, nil
}

func (f *webdavFile) Write(p []byte) (int, error) {
	if !f.wrFlag {
		return 0, fmt.Errorf("read-only")
	}
	end := int(f.off) + len(p)
	if end > len(f.buf) {
		grown := make([]byte, end)
		copy(grown, f.buf)
		f.buf = grown
	}
	n := copy(f.buf[f.off:], p)
	f.off += int64(n)
	f.dirty = true
	f.modTime = time.Now().UTC()
	return n, nil
}

func (f *webdavFile) Readdir(count int) ([]fs.FileInfo, error) {
	if !f.isDir {
		return nil, fmt.Errorf("not a directory")
	}
	entries, err := f.vfs.List(f.name)
	if err != nil {
		return nil, err
	}
	var infos []fs.FileInfo
	for _, e := range entries {
		infos = append(infos, &fileInfo{
			name:    e.Name,
			size:    e.Size,
			isDir:   e.IsDir,
			modTime: parseModTime(e.ModTime),
		})
	}
	return infos, nil
}

func (f *webdavFile) Stat() (fs.FileInfo, error) {
	return &fileInfo{
		name:    baseName(f.name),
		size:    int64(len(f.buf)),
		isDir:   f.isDir,
		modTime: f.modTime,
	}, nil
}

// fileInfo implements fs.FileInfo
type fileInfo struct {
	name    string
	size    int64
	isDir   bool
	modTime time.Time
}

func (fi *fileInfo) Name() string { return fi.name }
func (fi *fileInfo) Size() int64  { return fi.size }
func (fi *fileInfo) Mode() fs.FileMode {
	if fi.isDir {
		return fs.ModeDir | 0755
	}
	return 0644
}
func (fi *fileInfo) ModTime() time.Time {
	if fi.modTime.IsZero() {
		return time.Unix(0, 0).UTC()
	}
	return fi.modTime
}
func (fi *fileInfo) IsDir() bool      { return fi.isDir }
func (fi *fileInfo) Sys() interface{} { return nil }

func parseModTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func isAddrInUse(err error) bool {
	return strings.Contains(err.Error(), "address already in use") ||
		strings.Contains(err.Error(), "Only one usage of each socket address")
}

func normPath(p string) string {
	if p == "" || p == "." {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func baseName(path string) string {
	if path == "/" {
		return "/"
	}
	path = strings.TrimSuffix(path, "/")
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[i+1:]
	}
	return path
}
