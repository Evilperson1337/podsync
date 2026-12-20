package recovery

import (
	"archive/tar"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"filippo.io/age"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// SpaceError is a refusal before extraction. Callers preserve both byte counts in their error.
type SpaceError struct {
	RequiredBytes  uint64 `json:"required_bytes"`
	AvailableBytes uint64 `json:"available_bytes"`
}

func (e *SpaceError) Error() string {
	return fmt.Sprintf("restore rehearsal requires %d free bytes; %d bytes are available", e.RequiredBytes, e.AvailableBytes)
}

// Rehearsal is a historical successful check, not permission to apply a restore later.
type Rehearsal struct {
	ID             string    `json:"id"`
	BackupID       string    `json:"backup_id"`
	BackupSHA256   string    `json:"backup_sha256"`
	DatabaseSHA256 string    `json:"database_sha256"`
	SchemaVersion  int       `json:"schema_version"`
	MediaObjects   int       `json:"media_objects"`
	CreatedAt      time.Time `json:"created_at"`
}

func (v *Vault) openBackup(id string) (*os.File, error) {
	if !backupName.MatchString(id) {
		return nil, os.ErrNotExist
	}
	name := filepath.Join(v.config.Directory, id)
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrNotExist
	}
	return os.Open(name)
}

// CheckSpace runs before accepting a rehearsal; Rehearse repeats it before writing anything.
func (v *Vault) CheckSpace(id string) error {
	file, err := v.openBackup(id)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return err
	}
	return v.checkSpace(info.Size())
}

func (v *Vault) checkSpace(size int64) error {
	if size <= 0 || uint64(size) > math.MaxUint64/2 {
		return fmt.Errorf("invalid backup size")
	}
	available, err := v.freeSpace(v.config.Directory)
	if err != nil {
		return err
	}
	required := uint64(size) * 2
	if available < required {
		return &SpaceError{RequiredBytes: required, AvailableBytes: available}
	}
	return nil
}

// candidateName is the decrypted management database inside a rehearsal directory.
const candidateName = "management.sqlite"

// Rehearse decrypts a backup into a new private directory in the vault and verifies it there: the
// archive layout, the database checksum and schema, and the recorded media checksums against live
// storage. It never writes live data. A passing rehearsal keeps only its report.json; the
// decrypted candidate is removed whether the rehearsal passes or fails.
func (v *Vault) Rehearse(ctx context.Context, id string) (Rehearsal, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	report, stage, err := v.rehearse(ctx, id)
	if err != nil {
		return report, err
	}
	return report, os.Remove(filepath.Join(stage, candidateName))
}

// Swap closes whatever uses the management database, calls replace with the database's path, and
// opens it again. *mgmtstore.Store's Replace is one.
type Swap func(ctx context.Context, replace func(path string) error) error

// ErrRestoreOutcomeUnknown means a database swap may have happened but the store could not reopen.
var ErrRestoreOutcomeUnknown = errors.New("restore outcome needs inspection")

// ErrAppliedReloadFailed means the database was restored but runtime settings did not reload.
var ErrAppliedReloadFailed = errors.New("restore applied but runtime reload failed")

// ErrRestoreRolledBack means the restore failed after the swap, the preserved pre-restore database
// and running state were put back, and service resumed in the prior state.
var ErrRestoreRolledBack = errors.New("restore failed and was rolled back; live state was preserved")

// ErrRestoreRollbackFailed means the restore failed after the swap and the preserved database or
// running state could not be restored; the process must stay in maintenance until restart.
var ErrRestoreRollbackFailed = errors.New("restore failed and rollback did not finish; restart required")

// PreservedDatabase is the pre-restore database and its WAL files moved aside by a swap. Its
// Rollback moves them back and keeps the restored files beside them for inspection.
type PreservedDatabase struct {
	target string
	suffix string
	moved  []string
}

// Target returns the live management database path the restore swapped.
func (p PreservedDatabase) Target() string { return p.target }

// Rollback swaps the preserved pre-restore database files back into place. The restored database
// and its WAL files are moved aside with a ".rolled-back-restore-<time>-<nonce>" suffix, so both
// versions remain, and the vault backup is never touched. On failure it leaves the preserved files
// in place where possible and returns an error.
func (p PreservedDatabase) Rollback(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(p.moved) == 0 || p.suffix == "" {
		return fmt.Errorf("no preserved restore database is available")
	}
	for _, name := range p.moved {
		if _, err := os.Lstat(name + p.suffix); err != nil {
			return fmt.Errorf("preserved restore file %s is missing: %w", filepath.Base(name+p.suffix), err)
		}
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return err
	}
	asideSuffix := ".rolled-back-restore-" + time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(nonce[:])
	names := []string{p.target, p.target + "-wal", p.target + "-shm"}
	for _, name := range names {
		if _, err := os.Lstat(name + asideSuffix); err == nil {
			return fmt.Errorf("rolled-back restore path already exists")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	movedAside := []string{}
	for _, name := range names {
		if err := os.Rename(name, name+asideSuffix); err == nil {
			movedAside = append(movedAside, name)
		} else if !os.IsNotExist(err) {
			return errors.Join(err, restoreNames(movedAside, asideSuffix))
		}
	}
	movedBack := []string{}
	for _, name := range p.moved {
		if err := os.Rename(name+p.suffix, name); err != nil {
			var undo []error
			for _, restored := range movedBack {
				if undoErr := os.Rename(restored, restored+p.suffix); undoErr != nil {
					undo = append(undo, undoErr)
				}
			}
			undo = append(undo, restoreNames(movedAside, asideSuffix))
			return errors.Join(err, errors.Join(undo...))
		}
		movedBack = append(movedBack, name)
	}
	return nil
}

// Cutover is the running-process side of a restore. Swap replaces the database file while the
// store is closed and reopens it. AfterSwap runs reload, reconciliation and functional verification
// while the restored database is live; an error there triggers Rollback, which swaps the preserved
// database back and restores the previous runtime state. Rollback is optional for a stopped
// process or a test that has only a Swap.
type Cutover struct {
	Swap      Swap
	AfterSwap func(context.Context, Rehearsal) error
	Rollback  func(context.Context, PreservedDatabase, error) error
}

// Restore replaces the management database with the backup's, and only after a fresh rehearsal of
// that backup passes; a failed rehearsal leaves the database untouched. The rehearsal runs with
// the database open; swap closes it only for the file replacement. The previous database and any
// WAL files are kept beside it with a ".pre-restore-<time>" suffix. Callers put the typed
// confirmation of decision 0017 before it (services/admin, P6-7).
func (v *Vault) Restore(ctx context.Context, id, expectedBackupSHA256 string, swap Swap) (Rehearsal, error) {
	return v.RestoreCutover(ctx, id, expectedBackupSHA256, Cutover{Swap: swap})
}

// RestoreCutover is Restore with post-cutover runtime verification and automatic rollback. A
// failure after the swap returns ErrRestoreRolledBack when rollback restored the previous database
// and state, or ErrRestoreRollbackFailed (or ErrRestoreOutcomeUnknown for a failed swap) when the
// process must stay in maintenance. The cause is wrapped in the returned error.
func (v *Vault) RestoreCutover(ctx context.Context, id, expectedBackupSHA256 string, cutover Cutover) (Rehearsal, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	report, stage, err := v.rehearse(ctx, id)
	if err != nil {
		return report, err
	}
	candidate := filepath.Join(stage, candidateName)
	defer os.Remove(candidate)
	if expectedBackupSHA256 == "" || report.BackupSHA256 != expectedBackupSHA256 {
		return report, fmt.Errorf("backup changed since the confirmed rehearsal; review a new restore plan")
	}
	var preserved *PreservedDatabase
	if err := cutover.Swap(ctx, func(target string) error {
		restorePoint, err := replaceDatabaseKeeping(ctx, candidate, target)
		if err != nil {
			return err
		}
		preserved = &restorePoint
		return nil
	}); err != nil {
		if errors.Is(err, mgmtstore.ErrReplaceOutcomeUnknown) {
			return report, fmt.Errorf("%w: %v", ErrRestoreOutcomeUnknown, err)
		}
		return report, fmt.Errorf("restore could not finish: %w", err)
	}
	if cutover.AfterSwap == nil {
		return report, nil
	}
	if err := cutover.AfterSwap(ctx, report); err != nil {
		if preserved == nil {
			return report, fmt.Errorf("%w: %v", ErrRestoreOutcomeUnknown, err)
		}
		if cutover.Rollback == nil {
			return report, err
		}
		rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if rollbackErr := cutover.Rollback(rollbackCtx, *preserved, err); rollbackErr != nil {
			return report, fmt.Errorf("%w: %w (rollback failed: %v)", ErrRestoreRollbackFailed, err, rollbackErr)
		}
		return report, fmt.Errorf("%w: %w", ErrRestoreRolledBack, err)
	}
	return report, nil
}

// replaceDatabase swaps candidate into target without keeping a handle to the old files. The
// restore path uses replaceDatabaseKeeping so a failed cutover can roll back.
func replaceDatabase(ctx context.Context, candidate, target string) error {
	_, err := replaceDatabaseKeeping(ctx, candidate, target)
	return err
}

// replaceDatabaseKeeping copies candidate next to target first, so the final step is a rename on
// one filesystem. If that rename fails, the previous database is moved back. It returns the
// preserved pre-restore files for rollback.
func replaceDatabaseKeeping(ctx context.Context, candidate, target string) (PreservedDatabase, error) {
	var preserved PreservedDatabase
	staged, err := os.CreateTemp(filepath.Dir(target), ".restore-*")
	if err != nil {
		return preserved, err
	}
	defer os.Remove(staged.Name())
	_ = os.Chmod(staged.Name(), 0o600)
	source, err := os.Open(candidate)
	if err != nil {
		staged.Close()
		return preserved, err
	}
	_, copyErr := io.Copy(staged, &contextReader{ctx: ctx, reader: source})
	source.Close()
	syncErr := staged.Sync()
	closeErr := staged.Close()
	if err := errors.Join(copyErr, syncErr, closeErr, ctx.Err()); err != nil {
		return preserved, err
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return preserved, err
	}
	suffix := ".pre-restore-" + time.Now().UTC().Format("20060102T150405Z") + "-" + hex.EncodeToString(nonce[:])
	for _, name := range []string{target, target + "-wal", target + "-shm"} {
		if _, err := os.Lstat(name + suffix); err == nil {
			return preserved, fmt.Errorf("preserved restore path already exists")
		} else if !os.IsNotExist(err) {
			return preserved, err
		}
	}
	preserved = PreservedDatabase{target: target, suffix: suffix}
	for _, name := range []string{target, target + "-wal", target + "-shm"} {
		if err := os.Rename(name, name+suffix); err == nil {
			preserved.moved = append(preserved.moved, name)
			_ = os.Chmod(name+suffix, 0o600)
		} else if !os.IsNotExist(err) {
			return PreservedDatabase{}, errors.Join(err, restoreNames(preserved.moved, suffix))
		}
	}
	if err := os.Rename(staged.Name(), target); err != nil {
		return PreservedDatabase{}, errors.Join(err, restoreNames(preserved.moved, suffix))
	}
	return preserved, nil
}

func restoreNames(names []string, suffix string) error {
	var result error
	for _, name := range names {
		result = errors.Join(result, os.Rename(name+suffix, name))
	}
	return result
}

// rehearse returns the rehearsal directory with the verified candidate in it. On failure the
// directory is already removed.
func (v *Vault) rehearse(ctx context.Context, id string) (Rehearsal, string, error) {
	var report Rehearsal
	file, err := v.openBackup(id)
	if err != nil {
		return report, "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return report, "", err
	}
	if err := v.checkSpace(info.Size()); err != nil {
		return report, "", err
	}
	if v.config.IdentityFile == "" {
		return report, "", fmt.Errorf("an external recovery identity file is required for rehearsal")
	}
	key, err := os.ReadFile(v.config.IdentityFile)
	if err != nil {
		return report, "", fmt.Errorf("cannot read recovery identity file")
	}
	identities, err := age.ParseIdentities(strings.NewReader(string(key)))
	if err != nil || len(identities) != 1 {
		return report, "", fmt.Errorf("recovery identity file must contain one age X25519 private key")
	}
	identity, ok := identities[0].(*age.X25519Identity)
	if !ok {
		return report, "", fmt.Errorf("recovery identity must be X25519")
	}
	if identity.Recipient().String() != v.config.Recipient {
		return report, "", fmt.Errorf("recovery identity does not match the configured public recipient")
	}
	hash := sha256.New()
	decrypted, err := age.Decrypt(io.TeeReader(&contextReader{ctx: ctx, reader: file}, hash), identity)
	if err != nil {
		return report, "", fmt.Errorf("backup cannot be decrypted with the operator key")
	}
	stage, err := os.MkdirTemp(v.config.Directory, "rehearsal-")
	if err != nil {
		return report, "", err
	}
	success := false
	defer func() {
		if !success {
			os.RemoveAll(stage)
		}
	}()
	contents := tar.NewReader(decrypted)
	manifest, err := extractRehearsal(contents, stage, info.Size())
	if err != nil {
		return report, "", fmt.Errorf("backup rehearsal failed: %w", err)
	}
	// Tar EOF alone does not authenticate the final age chunk. Consume through encrypted EOF;
	// additional non-zero payload is refused rather than ignored after the tar terminator.
	if err := consumePadding(decrypted); err != nil {
		return report, "", fmt.Errorf("backup authentication failed: %w", err)
	}
	database := filepath.Join(stage, candidateName)
	size, digest, err := checksumFile(ctx, database)
	if err != nil {
		return report, "", err
	}
	if size != manifest.DatabaseBytes || digest != manifest.DatabaseSHA256 {
		return report, "", fmt.Errorf("backup database checksum mismatch")
	}
	schema, err := mgmtstore.ValidateSnapshot(ctx, database)
	if err != nil {
		return report, "", err
	}
	if schema != manifest.SchemaVersion {
		return report, "", fmt.Errorf("backup schema differs from its manifest")
	}
	current, err := v.inventory(ctx, nil)
	if err != nil {
		return report, "", err
	}
	if err := verifyMedia(manifest.Media, current); err != nil {
		return report, "", err
	}
	if err := ctx.Err(); err != nil {
		return report, "", err
	}
	report = Rehearsal{ID: filepath.Base(stage), BackupID: id, BackupSHA256: hex.EncodeToString(hash.Sum(nil)), DatabaseSHA256: digest, SchemaVersion: schema, MediaObjects: len(manifest.Media), CreatedAt: time.Now().UTC()}
	data, err := json.Marshal(report)
	if err != nil {
		return report, "", err
	}
	if err := os.WriteFile(filepath.Join(stage, "report.json"), data, 0600); err != nil {
		return report, "", err
	}
	success = true
	return report, stage, nil
}

func extractRehearsal(contents *tar.Reader, stage string, backupBytes int64) (Manifest, error) {
	var manifest Manifest
	header, err := contents.Next()
	if err != nil {
		return manifest, err
	}
	if header.Name != "manifest.json" || header.Typeflag != tar.TypeReg || header.Size <= 0 || header.Size > manifestLimit || header.Size > backupBytes {
		return manifest, fmt.Errorf("invalid backup manifest entry")
	}
	data, err := io.ReadAll(contents)
	if err != nil {
		return manifest, err
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return manifest, err
	}
	if manifest.Format != 1 || manifest.DatabaseBytes <= 0 || manifest.DatabaseBytes > backupBytes || len(manifest.DatabaseSHA256) != 64 {
		return manifest, fmt.Errorf("unsupported backup format or invalid database manifest")
	}
	header, err = contents.Next()
	if err != nil {
		return manifest, err
	}
	if header.Name != "management.sqlite" || header.Typeflag != tar.TypeReg || header.Size != manifest.DatabaseBytes {
		return manifest, fmt.Errorf("invalid backup database entry")
	}
	file, err := os.OpenFile(filepath.Join(stage, candidateName), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return manifest, err
	}
	_, copyErr := io.Copy(file, contents)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(copyErr, syncErr, closeErr); err != nil {
		return manifest, err
	}
	if _, err := contents.Next(); err != io.EOF {
		return manifest, fmt.Errorf("backup has unexpected entries or invalid archive termination")
	}
	return manifest, nil
}

func consumePadding(reader io.Reader) error {
	buffer := make([]byte, 32*1024)
	for {
		n, err := reader.Read(buffer)
		for _, b := range buffer[:n] {
			if b != 0 {
				return fmt.Errorf("unexpected backup payload")
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func checksumFile(ctx context.Context, name string) (int64, string, error) {
	file, err := os.Open(name)
	if err != nil {
		return 0, "", err
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, &contextReader{ctx: ctx, reader: file})
	return size, hex.EncodeToString(hash.Sum(nil)), err
}

func verifyMedia(recorded, current []archive.Object) error {
	objects := make(map[string]archive.Object, len(current))
	for _, object := range current {
		objects[object.Name] = object
	}
	seen := make(map[string]bool, len(recorded))
	for _, object := range recorded {
		if object.Name == "" || object.Name == "." || strings.HasPrefix(object.Name, "/") || strings.HasPrefix(object.Name, "../") || path.Clean(object.Name) != object.Name || strings.Contains(object.Name, "\\") || object.Size < 0 || len(object.SHA256) != 64 || seen[object.Name] {
			return fmt.Errorf("invalid media manifest")
		}
		seen[object.Name] = true
		found, ok := objects[object.Name]
		if !ok || found.Size != object.Size || found.SHA256 != object.SHA256 {
			return fmt.Errorf("media checksum verification failed; recorded objects are missing or changed")
		}
	}
	return nil
}

// Rehearsals returns the reports of passed rehearsals still in the vault.
func (v *Vault) Rehearsals(ctx context.Context) ([]Rehearsal, error) {
	entries, err := os.ReadDir(v.config.Directory)
	if err != nil {
		return nil, err
	}
	reports := []Rehearsal{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), "rehearsal-") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(v.config.Directory, entry.Name(), "report.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var report Rehearsal
		if err := json.Unmarshal(data, &report); err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	return reports, nil
}
