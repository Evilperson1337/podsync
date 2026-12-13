package recovery

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"filippo.io/age"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

const manifestLimit = 64 << 20

// Snapshotter supplies a consistent standalone database, not a copy of a live WAL file.
type Snapshotter interface {
	Snapshot(context.Context, string) error
}

// Inventory lists every media object with its SHA-256, as archive.Inventory does.
type Inventory func(context.Context, func(int, int)) ([]archive.Object, error)

// Vault owns one private backup directory: encrypted backups, rehearsal directories and reports.
type Vault struct {
	config    Config
	store     Snapshotter
	inventory Inventory
	mu        sync.Mutex
	freeSpace func(string) (uint64, error)
}

// Backup is one encrypted backup file in the vault. ID is its file name.
type Backup struct {
	ID        string    `json:"id"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"created_at"`
}

// Manifest is the first archive entry of a backup. Media records checksums only; media bytes stay
// with the storage layer.
type Manifest struct {
	Format         int              `json:"format"`
	CreatedAt      time.Time        `json:"created_at"`
	SchemaVersion  int              `json:"schema_version"`
	DatabaseSHA256 string           `json:"database_sha256"`
	DatabaseBytes  int64            `json:"database_bytes"`
	Media          []archive.Object `json:"media"`
}

// New opens the vault directory, creating it with mode 0700. store may be nil for a vault that
// only rehearses; Create then fails.
func New(config Config, store Snapshotter, inventory Inventory) (*Vault, error) {
	if config.Directory == "" || inventory == nil {
		return nil, fmt.Errorf("vault directory and media inventory are required")
	}
	if _, err := age.ParseX25519Recipient(config.Recipient); err != nil {
		return nil, fmt.Errorf("invalid backup recipient")
	}
	if err := os.MkdirAll(config.Directory, 0700); err != nil {
		return nil, err
	}
	info, err := os.Stat(config.Directory)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("recovery directory must be private (mode 0700)")
	}
	return &Vault{config: config, store: store, inventory: inventory, freeSpace: diskFree}, nil
}

var backupName = regexp.MustCompile(`^backup-[0-9]{8}T[0-9]{6}Z-[0-9]+\.age$`)

// List returns the vault's backups, newest first.
func (v *Vault) List(ctx context.Context) ([]Backup, error) {
	entries, err := os.ReadDir(v.config.Directory)
	if err != nil {
		return nil, err
	}
	backups := []Backup{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !backupName.MatchString(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		backups = append(backups, Backup{ID: entry.Name(), Size: info.Size(), CreatedAt: info.ModTime().UTC()})
	}
	sort.Slice(backups, func(i, j int) bool { return backups[i].ID > backups[j].ID })
	return backups, nil
}

// Create streams an uncompressed tar into age encryption. The only plaintext temporary file is
// the SQLite snapshot in a private directory, removed on both success and failure.
func (v *Vault) Create(ctx context.Context) (Backup, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	var result Backup
	if v.store == nil {
		return result, fmt.Errorf("this vault was opened without the management store")
	}
	temporary, err := os.MkdirTemp(v.config.Directory, ".snapshot-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(temporary)
	media, err := v.inventory(ctx, nil)
	if err != nil {
		return result, err
	}
	database := filepath.Join(temporary, "management.sqlite")
	if err := v.store.Snapshot(ctx, database); err != nil {
		return result, err
	}
	schema, err := mgmtstore.ValidateSnapshot(ctx, database)
	if err != nil {
		return result, err
	}
	size, digest, err := checksumFile(ctx, database)
	if err != nil {
		return result, err
	}
	manifest := Manifest{Format: 1, CreatedAt: time.Now().UTC(), SchemaVersion: schema, DatabaseSHA256: digest, DatabaseBytes: size, Media: media}
	encoded, err := json.Marshal(manifest)
	if err != nil {
		return result, err
	}
	if len(encoded) > manifestLimit {
		return result, fmt.Errorf("media manifest exceeds the 64 MiB format limit")
	}
	recipient, err := age.ParseX25519Recipient(v.config.Recipient)
	if err != nil {
		return result, err
	}
	output, err := os.CreateTemp(v.config.Directory, ".backup-*")
	if err != nil {
		return result, err
	}
	defer os.Remove(output.Name())
	defer output.Close()
	encrypted, err := age.Encrypt(output, recipient)
	if err != nil {
		return result, err
	}
	contents := tar.NewWriter(encrypted)
	if err := contents.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0600, Size: int64(len(encoded))}); err != nil {
		return result, err
	}
	if _, err := contents.Write(encoded); err != nil {
		return result, err
	}
	if err := contents.WriteHeader(&tar.Header{Name: "management.sqlite", Mode: 0600, Size: size}); err != nil {
		return result, err
	}
	snapshot, err := os.Open(database)
	if err != nil {
		return result, err
	}
	_, copyErr := io.Copy(contents, &contextReader{ctx: ctx, reader: snapshot})
	snapshot.Close()
	if copyErr != nil {
		return result, copyErr
	}
	if err := contents.Close(); err != nil {
		return result, err
	}
	if err := encrypted.Close(); err != nil {
		return result, err
	}
	if err := output.Sync(); err != nil {
		return result, err
	}
	info, err := output.Stat()
	if err != nil {
		return result, err
	}
	if err := output.Close(); err != nil {
		return result, err
	}
	id := "backup-" + manifest.CreatedAt.Format("20060102T150405Z") + "-" + filepath.Base(output.Name())[len(".backup-"):] + ".age"
	// Link publishes the complete encrypted file without ever replacing an existing backup.
	if err := os.Link(output.Name(), filepath.Join(v.config.Directory, id)); err != nil {
		return result, err
	}
	return Backup{ID: id, Size: info.Size(), CreatedAt: info.ModTime().UTC()}, nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}

// CanRehearse reports whether an operator identity file is configured.
func (v *Vault) CanRehearse() bool { return v.config.IdentityFile != "" }

// RemoveAbandoned deletes what an interrupted Create or Rehearse left behind: temporary snapshot
// and backup files, and decrypted candidates. Reports of passed rehearsals stay. Call it only when
// no other process is using the vault, such as at server start.
func (v *Vault) RemoveAbandoned() error {
	entries, err := os.ReadDir(v.config.Directory)
	if err != nil {
		return err
	}
	var result error
	for _, entry := range entries {
		name := filepath.Join(v.config.Directory, entry.Name())
		switch {
		case strings.HasPrefix(entry.Name(), ".snapshot-"), strings.HasPrefix(entry.Name(), ".backup-"):
			result = errors.Join(result, os.RemoveAll(name))
		case entry.IsDir() && strings.HasPrefix(entry.Name(), "rehearsal-"):
			if _, err := os.Stat(filepath.Join(name, "report.json")); err == nil {
				result = errors.Join(result, removeIfExists(filepath.Join(name, candidateName)))
			} else {
				result = errors.Join(result, os.RemoveAll(name))
			}
		}
	}
	return result
}

func removeIfExists(name string) error {
	if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
