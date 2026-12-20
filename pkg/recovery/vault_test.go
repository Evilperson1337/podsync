package recovery

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

type fixture struct {
	root       string
	media      string
	management string
	store      *mgmtstore.Store
	identity   *age.X25519Identity
	config     Config
	vault      *Vault
}

func backupSHA(t *testing.T, f *fixture, id string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(f.config.Directory, id))
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// newFixture builds a live installation: a management store with one user, two media files in
// local storage, and a vault with the operator's identity kept outside both.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	f := &fixture{root: root, media: filepath.Join(root, "media"), management: filepath.Join(root, "db", "management.db")}
	require.NoError(t, os.MkdirAll(filepath.Join(f.media, "feed"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Dir(f.management), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(f.media, "feed", "one.mp3"), []byte("first episode"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(f.media, "feed", "two.mp3"), []byte("second episode"), 0o600))

	store, _, err := mgmtstore.Open(ctx, f.management)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.store.Close() })
	f.store = store
	require.NoError(t, store.CreateUser(ctx, "alice", "hash", "administrator"))

	f.identity, err = age.GenerateX25519Identity()
	require.NoError(t, err)
	f.config = Config{
		Directory:    filepath.Join(root, "vault"),
		Recipient:    f.identity.Recipient().String(),
		IdentityFile: writeIdentity(t, filepath.Join(root, "keys"), f.identity),
	}
	f.vault = f.open(t, f.config)
	return f
}

func writeIdentity(t *testing.T, dir string, identity *age.X25519Identity) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	path := filepath.Join(dir, identity.Recipient().String()[:12]+".txt")
	require.NoError(t, os.WriteFile(path, []byte(identity.String()+"\n"), 0o600))
	return path
}

func (f *fixture) open(t *testing.T, config Config) *Vault {
	t.Helper()
	local, err := fs.NewLocal(f.media, false)
	require.NoError(t, err)
	vault, err := New(config, f.store, func(ctx context.Context, progress func(int, int)) ([]archive.Object, error) {
		return archive.Inventory(ctx, local, progress)
	})
	require.NoError(t, err)
	return vault
}

// liveState hashes every file of the live installation: the management database with its WAL
// files, and all media.
func (f *fixture) liveState(t *testing.T) map[string]string {
	t.Helper()
	state := map[string]string{}
	for _, dir := range []string{filepath.Dir(f.management), f.media} {
		require.NoError(t, filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			state[path] = hex.EncodeToString(sum[:])
			return nil
		}))
	}
	return state
}

func (f *fixture) rehearsalDirs(t *testing.T) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(f.config.Directory, "rehearsal-*"))
	require.NoError(t, err)
	return matches
}

func (f *fixture) backupPath(backup Backup) string {
	return filepath.Join(f.config.Directory, backup.ID)
}

// decrypt opens a backup with the operator identity and returns its archive entries.
func decrypt(t *testing.T, path string, identity age.Identity) (map[string][]byte, error) {
	t.Helper()
	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()
	plain, err := age.Decrypt(file, identity)
	if err != nil {
		return nil, err
	}
	entries := map[string][]byte{}
	contents := tar.NewReader(plain)
	for {
		header, err := contents.Next()
		if errors.Is(err, io.EOF) {
			return entries, nil
		}
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(contents)
		if err != nil {
			return nil, err
		}
		entries[header.Name] = data
	}
}

var craftedSequence int

// writeBackup encrypts hand-made archive entries into the vault, for backups Create would refuse.
func writeBackup(t *testing.T, f *fixture, manifest Manifest, database []byte) string {
	t.Helper()
	return writeBackupWithTrailer(t, f, manifest, database, nil)
}

// writeBackupWithTrailer also encrypts trailer after the tar terminator.
func writeBackupWithTrailer(t *testing.T, f *fixture, manifest Manifest, database, trailer []byte) string {
	t.Helper()
	encoded, err := json.Marshal(manifest)
	require.NoError(t, err)
	craftedSequence++
	id := "backup-20260101T000000Z-" + strconv.Itoa(craftedSequence) + ".age"
	file, err := os.OpenFile(filepath.Join(f.config.Directory, id), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	require.NoError(t, err)
	encrypted, err := age.Encrypt(file, f.identity.Recipient())
	require.NoError(t, err)
	contents := tar.NewWriter(encrypted)
	for _, entry := range []struct {
		name string
		data []byte
	}{{"manifest.json", encoded}, {"management.sqlite", database}} {
		require.NoError(t, contents.WriteHeader(&tar.Header{Name: entry.name, Mode: 0o600, Size: int64(len(entry.data))}))
		_, err := contents.Write(entry.data)
		require.NoError(t, err)
	}
	require.NoError(t, contents.Close())
	_, err = encrypted.Write(trailer)
	require.NoError(t, err)
	require.NoError(t, encrypted.Close())
	require.NoError(t, file.Close())
	return id
}

// snapshot returns a valid snapshot of the live store, optionally changed by statements.
func snapshot(t *testing.T, f *fixture, statements ...string) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "snapshot.sqlite")
	require.NoError(t, f.store.Snapshot(context.Background(), path))
	if len(statements) > 0 {
		database, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		for _, statement := range statements {
			_, err := database.Exec(statement)
			require.NoError(t, err)
		}
		require.NoError(t, database.Close())
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func manifestFor(t *testing.T, f *fixture, database []byte) Manifest {
	t.Helper()
	sum := sha256.Sum256(database)
	media, err := f.vault.inventory(context.Background(), nil)
	require.NoError(t, err)
	return Manifest{Format: 1, CreatedAt: time.Now().UTC(), SchemaVersion: schemaVersion(t, f), DatabaseSHA256: hex.EncodeToString(sum[:]), DatabaseBytes: int64(len(database)), Media: media}
}

func schemaVersion(t *testing.T, f *fixture) int {
	t.Helper()
	path := filepath.Join(t.TempDir(), "version.sqlite")
	require.NoError(t, f.store.Snapshot(context.Background(), path))
	version, err := mgmtstore.ValidateSnapshot(context.Background(), path)
	require.NoError(t, err)
	return version
}

func TestBackupRoundTripsThroughRehearsal(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	listed, err := f.vault.List(ctx)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, backup.ID, listed[0].ID)

	raw, err := os.ReadFile(f.backupPath(backup))
	require.NoError(t, err)
	assert.False(t, bytes.Contains(raw, []byte("SQLite format")), "the database is encrypted")
	assert.False(t, bytes.Contains(raw, []byte("feed/one.mp3")), "the manifest is encrypted")

	entries, err := decrypt(t, f.backupPath(backup), f.identity)
	require.NoError(t, err)
	var manifest Manifest
	require.NoError(t, json.Unmarshal(entries["manifest.json"], &manifest))
	require.Len(t, manifest.Media, 2, "the manifest records every media object")
	one := sha256.Sum256([]byte("first episode"))
	assert.Equal(t, "feed/one.mp3", manifest.Media[0].Name)
	assert.Equal(t, hex.EncodeToString(one[:]), manifest.Media[0].SHA256)
	assert.NotContains(t, string(entries["management.sqlite"]), "first episode", "media bytes stay with storage")

	before := f.liveState(t)
	report, err := f.vault.Rehearse(ctx, backup.ID)
	require.NoError(t, err)
	assert.Equal(t, backup.ID, report.BackupID)
	assert.Equal(t, 2, report.MediaObjects)
	assert.Equal(t, schemaVersion(t, f), report.SchemaVersion)
	assert.Equal(t, before, f.liveState(t), "a rehearsal never writes live data")

	dirs := f.rehearsalDirs(t)
	require.Len(t, dirs, 1)
	assert.Equal(t, report.ID, filepath.Base(dirs[0]))
	kept, err := os.ReadDir(dirs[0])
	require.NoError(t, err)
	require.Len(t, kept, 1, "a passed rehearsal keeps only its report, not the decrypted database")
	assert.Equal(t, "report.json", kept[0].Name())
	reports, err := f.vault.Rehearsals(ctx)
	require.NoError(t, err)
	assert.Equal(t, []Rehearsal{report}, normalize(reports))
}

// normalize drops the monotonic clock reading so reports read back from disk compare equal.
func normalize(reports []Rehearsal) []Rehearsal {
	for i := range reports {
		reports[i].CreatedAt = reports[i].CreatedAt.Round(0)
	}
	return reports
}

func TestBackupDecryptsOnlyWithOperatorKey(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)

	stranger, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	_, err = decrypt(t, f.backupPath(backup), stranger)
	require.Error(t, err, "age refuses any key but the operator's")

	t.Run("an identity that does not match the recipient is refused", func(t *testing.T) {
		config := f.config
		config.IdentityFile = writeIdentity(t, filepath.Join(f.root, "other-keys"), stranger)
		_, err := f.open(t, config).Rehearse(ctx, backup.ID)
		require.ErrorContains(t, err, "does not match the configured public recipient")
	})

	t.Run("a vault re-keyed to another operator cannot decrypt the old backup", func(t *testing.T) {
		config := f.config
		config.Recipient = stranger.Recipient().String()
		config.IdentityFile = writeIdentity(t, filepath.Join(f.root, "new-keys"), stranger)
		_, err := f.open(t, config).Rehearse(ctx, backup.ID)
		require.ErrorContains(t, err, "cannot be decrypted with the operator key")
	})

	t.Run("without an identity file there is no rehearsal", func(t *testing.T) {
		config := f.config
		config.IdentityFile = ""
		vault := f.open(t, config)
		assert.False(t, vault.CanRehearse())
		_, err := vault.Rehearse(ctx, backup.ID)
		require.ErrorContains(t, err, "identity file is required")
	})

	assert.Empty(t, f.rehearsalDirs(t))
}

func TestCorruptedBackupFailsRehearsalAndLiveDataIsUnchanged(t *testing.T) {
	ctx := context.Background()
	for name, damage := range map[string]func([]byte) []byte{
		"a flipped byte in the payload": func(data []byte) []byte {
			data[len(data)/2] ^= 0x01
			return data
		},
		"a flipped byte in the last chunk": func(data []byte) []byte {
			data[len(data)-20] ^= 0x80
			return data
		},
		"truncated":                 func(data []byte) []byte { return data[:len(data)-100] },
		"truncated at the header":   func(data []byte) []byte { return data[:100] },
		"trailing bytes after data": func(data []byte) []byte { return append(data, []byte("extra")...) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			backup, err := f.vault.Create(ctx)
			require.NoError(t, err)
			path := f.backupPath(backup)
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, damage(data), 0o600))

			before := f.liveState(t)
			_, err = f.vault.Rehearse(ctx, backup.ID)
			require.Error(t, err)
			_, err = f.vault.Restore(ctx, backup.ID, backupSHA(t, f, backup.ID), stopped(f.management))
			require.Error(t, err)
			assert.Equal(t, before, f.liveState(t), "live database and media are byte-for-byte unchanged")
			assert.Empty(t, f.rehearsalDirs(t), "a failed rehearsal leaves no decrypted files")
		})
	}
}

// The tar terminator can end before the encrypted stream does. Rehearsal reads the stream to its
// authenticated end, so losing whole trailing chunks or hiding data after the archive is refused.
func TestRehearsalAuthenticatesTheWholeStream(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	valid := snapshot(t, f)
	manifest := manifestFor(t, f, valid)

	const chunk = 64 << 10
	padding := make([]byte, chunk+1000)
	padded := writeBackupWithTrailer(t, f, manifest, valid, padding)
	_, err := f.vault.Rehearse(ctx, padded)
	require.NoError(t, err, "zero padding after the archive is accepted")

	// Drop the final chunk, which holds only padding: the stream now ends on a non-final chunk.
	path := filepath.Join(f.config.Directory, padded)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	tarBytes := 512 + roundBlock(len(mustJSON(t, manifest))) + 512 + roundBlock(len(valid)) + 1024
	last := (tarBytes + len(padding)) % chunk
	require.NotZero(t, last)
	require.NoError(t, os.WriteFile(path, data[:len(data)-last-16], 0o600))
	_, err = f.vault.Rehearse(ctx, padded)
	require.ErrorContains(t, err, "backup authentication failed")

	hidden := writeBackupWithTrailer(t, f, manifest, valid, []byte("hidden"))
	_, err = f.vault.Rehearse(ctx, hidden)
	require.ErrorContains(t, err, "unexpected backup payload")
}

func roundBlock(n int) int { return (n + 511) / 512 * 512 }

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	require.NoError(t, err)
	return data
}

func TestRehearsalRefusesSchemaMismatch(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)

	extraTable := snapshot(t, f, `CREATE TABLE unexpected (id INTEGER)`)
	id := writeBackup(t, f, manifestFor(t, f, extraTable), extraTable)
	_, err := f.vault.Rehearse(ctx, id)
	require.ErrorContains(t, err, "schema does not match its version")

	newer := snapshot(t, f, `PRAGMA user_version = 9999`)
	manifest := manifestFor(t, f, newer)
	manifest.SchemaVersion = 9999
	id = writeBackup(t, f, manifest, newer)
	_, err = f.vault.Rehearse(ctx, id)
	require.ErrorIs(t, err, mgmtstore.ErrSchemaNewer)

	valid := snapshot(t, f)
	manifest = manifestFor(t, f, valid)
	manifest.SchemaVersion--
	id = writeBackup(t, f, manifest, valid)
	_, err = f.vault.Rehearse(ctx, id)
	require.ErrorContains(t, err, "schema differs from its manifest")

	manifest = manifestFor(t, f, valid)
	manifest.Format = 2
	id = writeBackup(t, f, manifest, valid)
	_, err = f.vault.Rehearse(ctx, id)
	require.ErrorContains(t, err, "unsupported backup format")

	assert.Empty(t, f.rehearsalDirs(t))
}

func TestRehearsalRefusesChecksumMismatch(t *testing.T) {
	ctx := context.Background()

	t.Run("database", func(t *testing.T) {
		f := newFixture(t)
		valid := snapshot(t, f)
		manifest := manifestFor(t, f, valid)
		manifest.DatabaseSHA256 = strings.Repeat("0", 64)
		_, err := f.vault.Rehearse(ctx, writeBackup(t, f, manifest, valid))
		require.ErrorContains(t, err, "database checksum mismatch")
		assert.Empty(t, f.rehearsalDirs(t))
	})

	for name, change := range map[string]func(t *testing.T, media string){
		"changed media": func(t *testing.T, media string) {
			require.NoError(t, os.WriteFile(filepath.Join(media, "feed", "one.mp3"), []byte("first episodf"), 0o600))
		},
		"missing media": func(t *testing.T, media string) {
			require.NoError(t, os.Remove(filepath.Join(media, "feed", "two.mp3")))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			backup, err := f.vault.Create(ctx)
			require.NoError(t, err)
			change(t, f.media)
			before := f.liveState(t)
			_, err = f.vault.Rehearse(ctx, backup.ID)
			require.ErrorContains(t, err, "media checksum verification failed")
			_, err = f.vault.Restore(ctx, backup.ID, backupSHA(t, f, backup.ID), stopped(f.management))
			require.ErrorContains(t, err, "media checksum verification failed")
			assert.Equal(t, before, f.liveState(t))
			assert.Empty(t, f.rehearsalDirs(t))
		})
	}
}

func TestRestoreNeedsTwiceTheBackupSizeFree(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	required := uint64(backup.Size) * 2

	f.vault.freeSpace = func(string) (uint64, error) { return required - 1, nil }
	before := f.liveState(t)
	for name, run := range map[string]func() error{
		"check":    func() error { return f.vault.CheckSpace(backup.ID) },
		"rehearse": func() error { _, err := f.vault.Rehearse(ctx, backup.ID); return err },
		"restore": func() error {
			_, err := f.vault.Restore(ctx, backup.ID, backupSHA(t, f, backup.ID), stopped(f.management))
			return err
		},
	} {
		err := run()
		var space *SpaceError
		require.ErrorAs(t, err, &space, name)
		assert.Equal(t, required, space.RequiredBytes, name)
		assert.Equal(t, required-1, space.AvailableBytes, name)
		assert.Equal(t, "restore rehearsal requires "+strconv.FormatUint(required, 10)+" free bytes; "+strconv.FormatUint(required-1, 10)+" bytes are available", err.Error(), name)
	}
	assert.Equal(t, before, f.liveState(t))
	assert.Empty(t, f.rehearsalDirs(t), "the space check runs before anything is extracted")

	f.vault.freeSpace = func(string) (uint64, error) { return required, nil }
	_, err = f.vault.Rehearse(ctx, backup.ID)
	require.NoError(t, err, "exactly twice the backup size is enough")
}

func TestDiskFreeMeasuresTheVaultFilesystem(t *testing.T) {
	free, err := diskFree(t.TempDir())
	require.NoError(t, err)
	assert.Positive(t, free)
}

func TestRestoreAppliesOnlyAfterAPassingRehearsal(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	good, err := f.vault.Create(ctx)
	require.NoError(t, err)
	require.NoError(t, f.store.CreateUser(ctx, "bob", "hash", "administrator"))

	bad := writeBackup(t, f, manifestFor(t, f, []byte("not a database")), []byte("not a database"))
	_, err = f.vault.Restore(ctx, bad, backupSHA(t, f, bad), stopped(f.management))
	require.ErrorContains(t, err, "file is not a database")
	_, err = f.store.UserByName(ctx, "bob")
	require.NoError(t, err, "a failed rehearsal leaves the live store as it was")

	require.NoError(t, f.store.Close())
	before := f.liveState(t)
	report, err := f.vault.Restore(ctx, good.ID, backupSHA(t, f, good.ID), stopped(f.management))
	require.NoError(t, err)
	assert.Equal(t, good.ID, report.BackupID)

	f.store, _, err = mgmtstore.Open(ctx, f.management)
	require.NoError(t, err)
	_, err = f.store.UserByName(ctx, "alice")
	require.NoError(t, err, "the restored store holds the backup's data")
	_, err = f.store.UserByName(ctx, "bob")
	require.Error(t, err, "changes made after the backup are gone")

	previous, err := filepath.Glob(f.management + ".pre-restore-*")
	require.NoError(t, err)
	require.Len(t, previous, 1, "the replaced database is kept beside the restored one")
	if runtime.GOOS != "windows" {
		for _, path := range []string{f.management, previous[0]} {
			info, err := os.Stat(path)
			require.NoError(t, err, path)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), path)
		}
	}
	data, err := os.ReadFile(previous[0])
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	assert.Equal(t, before[f.management], hex.EncodeToString(sum[:]))
	kept, err := os.ReadDir(filepath.Join(f.config.Directory, report.ID))
	require.NoError(t, err)
	require.Len(t, kept, 1, "the decrypted candidate is removed after it is applied")
}

// stopped is the swap for a database nothing has open.
func stopped(target string) Swap {
	return func(_ context.Context, replace func(string) error) error { return replace(target) }
}

func TestRestoreSwapsTheOpenStore(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	require.NoError(t, f.store.CreateUser(ctx, "bob", "hash", "administrator"))

	report, err := f.vault.Restore(ctx, backup.ID, backupSHA(t, f, backup.ID), f.store.Replace)
	require.NoError(t, err)
	assert.Equal(t, backup.ID, report.BackupID)
	_, err = f.store.UserByName(ctx, "alice")
	require.NoError(t, err, "the same open store now reads the backup's data")
	_, err = f.store.UserByName(ctx, "bob")
	require.Error(t, err, "changes made after the backup are gone")
	require.NoError(t, f.store.CreateUser(ctx, "carol", "hash", "administrator"), "the reopened store takes writes")
}

func TestRapidRestoresPreserveEveryPreviousDatabase(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "management.db")
	candidate := filepath.Join(dir, "candidate.db")
	require.NoError(t, os.WriteFile(candidate, []byte("replacement"), 0600))
	for _, previous := range []string{"first", "second"} {
		require.NoError(t, os.WriteFile(target, []byte(previous), 0600))
		require.NoError(t, replaceDatabase(context.Background(), candidate, target))
	}
	kept, err := filepath.Glob(target + ".pre-restore-*")
	require.NoError(t, err)
	require.Len(t, kept, 2)
	values := make([]string, 0, 2)
	for _, name := range kept {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		values = append(values, string(data))
	}
	assert.ElementsMatch(t, []string{"first", "second"}, values)
	if runtime.GOOS != "windows" {
		for _, name := range append(kept, target) {
			info, err := os.Stat(name)
			require.NoError(t, err, name)
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm(), name)
		}
	}
}

func TestRestoreRejectsBackupChangedAfterConfirmedRehearsal(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	first, err := f.vault.Create(ctx)
	require.NoError(t, err)
	expected := backupSHA(t, f, first.ID)
	require.NoError(t, f.store.CreateUser(ctx, "bob", "hash", "administrator"))
	second, err := f.vault.Create(ctx)
	require.NoError(t, err)
	other, err := os.ReadFile(filepath.Join(f.config.Directory, second.ID))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(f.config.Directory, first.ID), other, 0600))
	_, err = f.vault.Restore(ctx, first.ID, expected, f.store.Replace)
	require.ErrorContains(t, err, "backup changed since the confirmed rehearsal")
	_, err = f.store.UserByName(ctx, "bob")
	require.NoError(t, err, "a changed backup never reaches the live store")
}

func TestRemoveAbandonedKeepsOnlyReports(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	passed, err := f.vault.Rehearse(ctx, backup.ID)
	require.NoError(t, err)

	vault := f.config.Directory
	require.NoError(t, os.WriteFile(filepath.Join(vault, passed.ID, candidateName), []byte("plain"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(vault, "rehearsal-interrupted"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(vault, "rehearsal-interrupted", candidateName), []byte("plain"), 0o600))
	require.NoError(t, os.MkdirAll(filepath.Join(vault, ".snapshot-1"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(vault, ".backup-2"), []byte("partial"), 0o600))

	require.NoError(t, f.vault.RemoveAbandoned())
	entries, err := os.ReadDir(vault)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	assert.ElementsMatch(t, []string{backup.ID, passed.ID}, names)
	kept, err := os.ReadDir(filepath.Join(vault, passed.ID))
	require.NoError(t, err)
	require.Len(t, kept, 1)
	assert.Equal(t, "report.json", kept[0].Name())
}

func TestUnknownBackupIDsAreNotFound(t *testing.T) {
	f := newFixture(t)
	for _, id := range []string{"../management.db", "backup-1.age", ".backup-1", "backup-20260101T000000Z-1.age"} {
		_, err := f.vault.Rehearse(context.Background(), id)
		require.ErrorIs(t, err, os.ErrNotExist, id)
	}
}

func TestConfigValidation(t *testing.T) {
	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	recipient := identity.Recipient().String()
	root := t.TempDir()
	media := filepath.Join(root, "media")
	management := filepath.Join(root, "db", "management.db")

	for name, test := range map[string]struct {
		config Config
		err    string
	}{
		"disabled":                       {config: Config{}},
		"valid":                          {config: Config{Directory: filepath.Join(root, "vault"), Recipient: recipient, IdentityFile: filepath.Join(root, "key.txt")}},
		"keys without a directory":       {config: Config{Recipient: recipient}, err: "recovery.directory is required"},
		"private key as recipient":       {config: Config{Directory: filepath.Join(root, "vault"), Recipient: identity.String()}, err: "age X25519 public recipient"},
		"vault inside media":             {config: Config{Directory: filepath.Join(media, "vault"), Recipient: recipient}, err: "outside media storage"},
		"identity inside media":          {config: Config{Directory: filepath.Join(root, "vault"), Recipient: recipient, IdentityFile: filepath.Join(media, "key.txt")}, err: "outside media storage"},
		"identity inside the vault":      {config: Config{Directory: filepath.Join(root, "vault"), Recipient: recipient, IdentityFile: filepath.Join(root, "vault", "key.txt")}, err: "outside the vault"},
		"management database in a vault": {config: Config{Directory: filepath.Join(root, "db"), Recipient: recipient}, err: "outside the recovery directory"},
	} {
		err := test.config.Validate(media, management)
		if test.err == "" {
			assert.NoError(t, err, name)
		} else {
			assert.ErrorContains(t, err, test.err, name)
		}
	}
}

func TestRestoreCutoverRollsBackAfterVerificationFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	require.NoError(t, f.store.CreateUser(ctx, "bob", "hash", "administrator"))
	restoredBefore := f.backupPath(backup)
	backupBytes, err := os.ReadFile(restoredBefore)
	require.NoError(t, err)

	verificationErr := errors.New("post-restore verification failed")
	rollback := func(ctx context.Context, preserved PreservedDatabase, _ error) error {
		return f.store.Replace(ctx, func(string) error { return preserved.Rollback(ctx) })
	}
	_, err = f.vault.RestoreCutover(ctx, backup.ID, backupSHA(t, f, backup.ID), Cutover{
		Swap:      f.store.Replace,
		AfterSwap: func(context.Context, Rehearsal) error { return verificationErr },
		Rollback:  rollback,
	})
	require.ErrorIs(t, err, verificationErr)
	require.ErrorIs(t, err, ErrRestoreRolledBack)
	assert.Contains(t, err.Error(), "live state was preserved")

	_, err = f.store.UserByName(ctx, "alice")
	require.NoError(t, err, "the pre-restore database is live again")
	_, err = f.store.UserByName(ctx, "bob")
	require.NoError(t, err, "changes made after the backup were preserved by rollback")
	assert.False(t, f.store.Replacing())

	pre, err := filepath.Glob(f.management + ".pre-restore-*")
	require.NoError(t, err)
	assert.Empty(t, pre, "the preserved database moved back to the live path")
	aside, err := filepath.Glob(f.management + ".rolled-back-restore-*")
	require.NoError(t, err)
	assert.Len(t, aside, 1, "the discarded restored database is kept for inspection")
	after, err := os.ReadFile(restoredBefore)
	require.NoError(t, err)
	assert.Equal(t, backupBytes, after, "the vault backup file is untouched")
}

func TestRestoreCutoverReportsRollbackFailure(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backup, err := f.vault.Create(ctx)
	require.NoError(t, err)
	require.NoError(t, f.store.CreateUser(ctx, "bob", "hash", "administrator"))

	verificationErr := errors.New("post-restore verification failed")
	rollbackErr := errors.New("rollback disk refused")
	_, err = f.vault.RestoreCutover(ctx, backup.ID, backupSHA(t, f, backup.ID), Cutover{
		Swap:      f.store.Replace,
		AfterSwap: func(context.Context, Rehearsal) error { return verificationErr },
		Rollback:  func(context.Context, PreservedDatabase, error) error { return rollbackErr },
	})
	require.ErrorIs(t, err, verificationErr)
	require.ErrorIs(t, err, ErrRestoreRollbackFailed)
	assert.Contains(t, err.Error(), "rollback disk refused")
	assert.Contains(t, err.Error(), "restart required")
}
