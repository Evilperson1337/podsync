package fs

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

// LocalConfig is the storage configuration for local file system
type LocalConfig struct {
	DataDir string `toml:"data_dir" doc:"Directory for episodes and feed files. Defaults to a \"data\" directory next to the configuration file."`
}

// Local implements local file storage
type Local struct {
	rootDir      string
	WebUIEnabled bool
}

// RootDir returns the configured root directory for local storage.
// Inputs: none.
// Outputs: root directory path.
// Example usage:
//
//	root := local.RootDir()
//
// Notes: Used to derive related paths (e.g., signatures directory).
func (l *Local) RootDir() string {
	return l.rootDir
}

// NewLocal creates a Local storage backend rooted at rootDir. rootDir is not created here; callers
// are expected to ensure it exists (BeginPublish creates the subdirectories it needs on demand).
func NewLocal(rootDir string, webUIEnabled bool) (*Local, error) {
	return &Local{rootDir: rootDir, WebUIEnabled: webUIEnabled}, nil
}

// Open implements http.FileSystem, serving files under rootDir. As a special case, "/index.html" is
// served from the embedded web UI directory instead of rootDir when WebUIEnabled is set, so the
// public feed listing page isn't confused with a real "index.html" episode/feed file.
func (l *Local) Open(name string) (http.File, error) {
	if name == "/index.html" && l.WebUIEnabled {
		return os.Open("./html/index.html")
	}
	path := filepath.Join(l.rootDir, name)
	return os.Open(path)
}

// Delete removes name from storage.
func (l *Local) Delete(_ctx context.Context, name string) error {
	path := filepath.Join(l.rootDir, name)
	if err := os.Remove(path); err != nil {
		return fmt.Errorf("failed to delete file %s: %w", path, err)
	}
	return nil
}

// Create writes reader's content to name via a staged publish session, so a reader can never
// observe a partially written file at name.
func (l *Local) Create(_ctx context.Context, name string, reader io.Reader) (int64, error) {
	session, err := l.BeginPublish(context.Background(), name)
	if err != nil {
		return 0, err
	}
	defer session.Abort()
	if _, err := io.Copy(session, reader); err != nil {
		return 0, errors.Wrap(err, "failed to stage file")
	}
	return session.Commit(context.Background())
}

// BeginPublish stages a new file for name in the same directory it will finally live in, so the
// eventual rename in Commit is same-filesystem and therefore atomic.
func (l *Local) BeginPublish(_ctx context.Context, name string) (PublishSession, error) {
	path := filepath.Join(l.rootDir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, errors.Wrapf(err, "failed to mkdir: %s", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return nil, errors.Wrap(err, "failed to create temporary destination file")
	}
	return &localPublishSession{file: tmp, tmpPath: tmp.Name(), finalPath: path}, nil
}

type localPublishSession struct {
	file      *os.File
	tmpPath   string
	finalPath string
	closed    bool
}

// Write implements io.Writer, writing to the staged temporary file.
func (s *localPublishSession) Write(p []byte) (int, error) { return s.file.Write(p) }

// Close closes the underlying temporary file. It is idempotent: Commit and Abort both call it, and
// whichever runs first performs the actual close.
func (s *localPublishSession) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.file.Close()
}

// Commit syncs and closes the staged file, then renames it into place at finalPath. The rename is
// atomic (same directory, same filesystem; see BeginPublish), so readers never see a partial file.
func (s *localPublishSession) Commit(_ctx context.Context) (int64, error) {
	if err := s.file.Sync(); err != nil {
		return 0, errors.Wrap(err, "failed to sync temporary file")
	}
	info, err := s.file.Stat()
	if err != nil {
		return 0, errors.Wrap(err, "failed to stat temporary file")
	}
	if err := s.Close(); err != nil {
		return 0, errors.Wrap(err, "failed to close temporary file")
	}
	if err := os.Rename(s.tmpPath, s.finalPath); err != nil {
		return 0, errors.Wrap(err, "failed to publish temporary file")
	}
	return info.Size(), nil
}

// Abort discards the staged file. Callers are expected to defer Abort unconditionally right after
// BeginPublish; calling it after a successful Commit is a safe no-op, since tmpPath has already
// been renamed away by then and os.Remove's "not exist" error is swallowed here.
func (s *localPublishSession) Abort() error {
	_ = s.Close()
	if err := os.Remove(s.tmpPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// Size returns the size in bytes of the stored file name.
func (l *Local) Size(_ctx context.Context, name string) (int64, error) {
	file, err := l.Open(name)
	if err != nil {
		return 0, err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return 0, err
	}

	return stat.Size(), nil
}
