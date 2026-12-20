package fs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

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

// localStorageName validates name as a relative storage object name and converts it for the local
// filesystem. Names are slash-separated object paths under the storage root: absolute paths, dot
// segments, backslashes, colons, control characters and names that would escape or are not valid
// on the host are refused on every platform.
func localStorageName(name string) (string, error) {
	if name == "" {
		return "", errors.New("storage name is empty")
	}
	if strings.ContainsRune(name, '\\') {
		return "", errors.Errorf("storage name %q contains a backslash", name)
	}
	if strings.ContainsRune(name, ':') {
		return "", errors.Errorf("storage name %q contains a colon", name)
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", errors.Errorf("storage name %q contains a control character", name)
		}
	}
	if strings.HasPrefix(name, "/") || path.IsAbs(name) || filepath.IsAbs(name) || filepath.VolumeName(name) != "" {
		return "", errors.Errorf("storage name %q is absolute", name)
	}
	if path.Clean(name) != name {
		return "", errors.Errorf("storage name %q is not a clean relative path", name)
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return "", errors.Errorf("storage name %q has an invalid path segment", name)
		}
	}
	local, err := filepath.Localize(name)
	if err != nil {
		return "", errors.Wrapf(err, "storage name %q is not local", name)
	}
	if !filepath.IsLocal(local) || filepath.IsAbs(local) || filepath.VolumeName(local) != "" {
		return "", errors.Errorf("storage name %q is not local", name)
	}
	return local, nil
}

func (l *Local) rootPath() string {
	if l.rootDir == "" {
		return "."
	}
	return l.rootDir
}

// resolveLocal validates name and checks the resulting path stays under the storage root.
func (l *Local) resolveLocal(name string) (localName, fullPath string, err error) {
	localName, err = localStorageName(name)
	if err != nil {
		return "", "", err
	}
	root, err := filepath.Abs(l.rootPath())
	if err != nil {
		return "", "", errors.Wrap(err, "resolve storage root")
	}
	full := filepath.Join(root, localName)
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == "" || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", "", errors.Errorf("storage name %q escapes the storage root", name)
	}
	return localName, full, nil
}

// rootedFile keeps the os.Root handle open for the lifetime of an opened file, so closing the file
// also releases the root handle.
type rootedFile struct {
	*os.File
	root *os.Root
}

func (f *rootedFile) Close() error {
	err := f.File.Close()
	if f.root != nil {
		if rootErr := f.root.Close(); err == nil {
			err = rootErr
		}
		f.root = nil
	}
	return err
}

// Open implements http.FileSystem, serving regular files under rootDir. Names are validated as
// relative storage object names and confined with os.OpenRoot, so neither dot segments nor
// symbolic links can escape the root. Directories are never served. As a special case,
// "/index.html" is served from the embedded web UI directory instead of rootDir when WebUIEnabled
// is set, so the public feed listing page isn't confused with a real "index.html" episode/feed
// file.
func (l *Local) Open(name string) (http.File, error) {
	if name == "/index.html" && l.WebUIEnabled {
		return os.Open("./html/index.html")
	}
	localName, fullPath, err := l.resolveLocal(name)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(l.rootPath())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, &os.PathError{Op: "open", Path: fullPath, Err: os.ErrNotExist}
		}
		return nil, err
	}
	file, err := root.Open(localName)
	if err != nil {
		_ = root.Close()
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		_ = root.Close()
		return nil, err
	}
	if info.IsDir() {
		_ = file.Close()
		_ = root.Close()
		return nil, &os.PathError{Op: "open", Path: fullPath, Err: os.ErrNotExist}
	}
	return &rootedFile{File: file, root: root}, nil
}

// Delete removes name from storage.
func (l *Local) Delete(_ctx context.Context, name string) error {
	localName, fullPath, err := l.resolveLocal(name)
	if err != nil {
		return fmt.Errorf("failed to delete file %s: %w", name, err)
	}
	root, err := os.OpenRoot(l.rootPath())
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("failed to delete file %s: %w", fullPath, os.ErrNotExist)
		}
		return fmt.Errorf("failed to delete file %s: %w", fullPath, err)
	}
	defer func() { _ = root.Close() }()
	if err := root.Remove(localName); err != nil {
		return fmt.Errorf("failed to delete file %s: %w", fullPath, err)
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

func createRootTemp(root *os.Root, dir, base string) (*os.File, string, error) {
	for i := 0; i < 100; i++ {
		var random [8]byte
		if _, err := rand.Read(random[:]); err != nil {
			return nil, "", err
		}
		name := filepath.Join(dir, base+".tmp-"+hex.EncodeToString(random[:]))
		file, err := root.OpenFile(name, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
		if err == nil {
			return file, name, nil
		}
		if !os.IsExist(err) {
			return nil, "", err
		}
	}
	return nil, "", errors.New("failed to create a unique temporary file")
}

// BeginPublish stages a new file for name in the same directory it will finally live in, so the
// eventual rename in Commit is same-filesystem and therefore atomic. The name is validated and all
// operations stay confined under the storage root with os.Root.
func (l *Local) BeginPublish(_ctx context.Context, name string) (PublishSession, error) {
	localName, fullPath, err := l.resolveLocal(name)
	if err != nil {
		return nil, err
	}
	rootPath := l.rootPath()
	if err := os.MkdirAll(rootPath, 0755); err != nil {
		return nil, errors.Wrapf(err, "failed to mkdir: %s", filepath.Dir(fullPath))
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to open storage root: %s", rootPath)
	}
	parent := filepath.Dir(localName)
	if parent != "." {
		if err := root.MkdirAll(parent, 0755); err != nil {
			_ = root.Close()
			return nil, errors.Wrapf(err, "failed to mkdir: %s", filepath.Dir(fullPath))
		}
	}
	tmp, tmpPath, err := createRootTemp(root, parent, filepath.Base(localName))
	if err != nil {
		_ = root.Close()
		return nil, errors.Wrap(err, "failed to create temporary destination file")
	}
	return &localPublishSession{root: root, file: tmp, tmpPath: tmpPath, finalPath: localName}, nil
}

type localPublishSession struct {
	root      *os.Root
	file      *os.File
	tmpPath   string
	finalPath string
	closed    bool
	finished  bool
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

func (s *localPublishSession) closeRoot() error {
	if s.root == nil {
		return nil
	}
	err := s.root.Close()
	s.root = nil
	return err
}

// Commit syncs and closes the staged file, then renames it into place at finalPath. The rename is
// atomic (same directory, same filesystem; see BeginPublish), so readers never see a partial file.
func (s *localPublishSession) Commit(_ctx context.Context) (int64, error) {
	if s.finished {
		return 0, errors.New("publish session is already finished")
	}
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
	if err := s.root.Rename(s.tmpPath, s.finalPath); err != nil {
		return 0, errors.Wrap(err, "failed to publish temporary file")
	}
	s.finished = true
	if err := s.closeRoot(); err != nil {
		return 0, errors.Wrap(err, "failed to close storage root")
	}
	return info.Size(), nil
}

// Abort discards the staged file. Callers are expected to defer Abort unconditionally right after
// BeginPublish; calling it after a successful Commit is a safe no-op, since tmpPath has already
// been renamed away by then and os.Remove's "not exist" error is swallowed here.
func (s *localPublishSession) Abort() error {
	_ = s.Close()
	if s.finished {
		return nil
	}
	var err error
	if s.root != nil {
		if removeErr := s.root.Remove(s.tmpPath); removeErr != nil && !os.IsNotExist(removeErr) {
			err = removeErr
		}
	}
	s.finished = true
	if rootErr := s.closeRoot(); err == nil && rootErr != nil {
		err = rootErr
	}
	return err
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
