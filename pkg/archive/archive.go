// Package archive inventories storage and copies verified objects without deleting the source.
package archive

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"

	"github.com/mxpv/podsync/pkg/fs"
)

type Object struct {
	fs.Object
	SHA256 string `json:"sha256"`
}

// Report is a completed inventory together with its classification findings.
type Report struct {
	Objects       []Object       `json:"objects"`
	Findings      []Finding      `json:"findings"`
	FindingCounts map[string]int `json:"finding_counts"`
}

// Checkpoints records migration ownership before a write and verification after a full read-back.
type Checkpoints interface {
	MigrationObjects(context.Context, string) (map[string]string, error)
	StageMigrationObject(context.Context, string, string, string, int64) error
	VerifyMigrationObject(context.Context, string, string) error
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// Checksum reads the entire object through the authenticated storage interface.
func Checksum(ctx context.Context, storage fs.ArchiveStorage, name string) (string, int64, error) {
	reader, err := storage.OpenObject(ctx, name)
	if err != nil {
		return "", 0, err
	}
	defer reader.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, contextReader{ctx, reader})
	if err != nil {
		return "", size, err
	}
	return hex.EncodeToString(hash.Sum(nil)), size, nil
}

// Inventory hashes every regular object. A concurrent size change invalidates the scan.
func Inventory(ctx context.Context, storage fs.ArchiveStorage, progress func(int, int)) ([]Object, error) {
	listed, err := storage.ListObjects(ctx)
	if err != nil {
		return nil, err
	}
	objects := make([]Object, 0, len(listed))
	for i, item := range listed {
		checksum, size, err := Checksum(ctx, storage, item.Name)
		if err != nil {
			return nil, err
		}
		if size != item.Size {
			return nil, fmt.Errorf("object changed while inventory was being read: %s", item.Name)
		}
		objects = append(objects, Object{Object: item, SHA256: checksum})
		if progress != nil {
			progress(i+1, len(listed))
		}
	}
	return objects, nil
}

func sameManifest(a, b []Object) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || a[i].Size != b[i].Size || a[i].SHA256 != b[i].SHA256 {
			return false
		}
	}
	return true
}

// Migrate copies or rechecks every object, persisting per-object checkpoints. It never switches
// configuration or removes source data. The caller switches only after this function succeeds.
func Migrate(ctx context.Context, source, destination fs.ArchiveStorage, checkpoints Checkpoints, id string, progress func(int, int)) ([]Object, error) {
	manifest, err := Inventory(ctx, source, nil)
	if err != nil {
		return nil, err
	}
	owned, err := checkpoints.MigrationObjects(ctx, id)
	if err != nil {
		return nil, err
	}
	for i, item := range manifest {
		sum, size, readErr := Checksum(ctx, destination, item.Name)
		matches := readErr == nil && sum == item.SHA256 && size == item.Size
		if readErr != nil && !os.IsNotExist(readErr) {
			return nil, readErr
		}
		if !matches && readErr == nil && owned[item.Name] == "" {
			return nil, fmt.Errorf("destination already contains a different object: %s", item.Name)
		}
		if err := checkpoints.StageMigrationObject(ctx, id, item.Name, item.SHA256, item.Size); err != nil {
			return nil, err
		}
		if !matches {
			if err := copyObject(ctx, source, destination, item); err != nil {
				return nil, err
			}
		}
		sum, size, err = Checksum(ctx, destination, item.Name)
		if err != nil {
			return nil, err
		}
		if sum != item.SHA256 || size != item.Size {
			return nil, fmt.Errorf("destination checksum did not verify: %s", item.Name)
		}
		if err := checkpoints.VerifyMigrationObject(ctx, id, item.Name); err != nil {
			return nil, err
		}
		if progress != nil {
			progress(i+1, len(manifest))
		}
	}
	final, err := Inventory(ctx, source, nil)
	if err != nil {
		return nil, err
	}
	if !sameManifest(manifest, final) {
		return nil, fmt.Errorf("source changed during migration; resume before switching storage")
	}
	// Recheck every destination after all copies, so an earlier verified object cannot silently
	// become corrupt while later objects are copied.
	for _, item := range manifest {
		sum, size, err := Checksum(ctx, destination, item.Name)
		if err != nil {
			return nil, err
		}
		if sum != item.SHA256 || size != item.Size {
			return nil, fmt.Errorf("destination changed after verification: %s", item.Name)
		}
	}
	return manifest, nil
}

func copyObject(ctx context.Context, source, destination fs.ArchiveStorage, item Object) error {
	reader, err := source.OpenObject(ctx, item.Name)
	if err != nil {
		return err
	}
	defer reader.Close()
	session, err := destination.BeginPublish(ctx, item.Name)
	if err != nil {
		return err
	}
	defer session.Abort()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(session, hash), contextReader{ctx, reader})
	if err != nil {
		return err
	}
	if size != item.Size || hex.EncodeToString(hash.Sum(nil)) != item.SHA256 {
		return fmt.Errorf("source changed while copying: %s", item.Name)
	}
	_, err = session.Commit(ctx)
	return err
}
