package archive_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/mgmtstore"
)

type interruptedStorage struct {
	fs.ArchiveStorage
	fail   string
	copies map[string]int
}

func (s *interruptedStorage) BeginPublish(ctx context.Context, name string) (fs.PublishSession, error) {
	if name == s.fail {
		return nil, errors.New("simulated interruption")
	}
	s.copies[name]++
	return s.ArchiveStorage.BeginPublish(ctx, name)
}

func TestMigrationResumesFromDurableCheckpointsWithoutRemovingSource(t *testing.T) {
	for _, corrupt := range []bool{false, true} {
		t.Run(map[bool]string{false: "resume", true: "repair_corrupt_copy"}[corrupt], func(t *testing.T) {
			ctx := t.Context()
			source, err := fs.NewLocal(t.TempDir(), false)
			require.NoError(t, err)
			destination, err := fs.NewLocal(t.TempDir(), false)
			require.NoError(t, err)
			for name, body := range map[string]string{"a file.mp3": "first-media", "b.mp3": "second-media", "show.xml": "<rss/>"} {
				_, err := source.Create(ctx, name, strings.NewReader(body))
				require.NoError(t, err)
			}
			before, err := archive.Inventory(ctx, source, nil)
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "management.db")
			store, _, err := mgmtstore.Open(ctx, path)
			require.NoError(t, err)
			target := &interruptedStorage{ArchiveStorage: destination, fail: "b.mp3", copies: map[string]int{}}
			_, err = archive.Migrate(ctx, source, target, store, "migration-1", nil)
			require.ErrorContains(t, err, "interruption")
			require.Equal(t, 1, target.copies["a file.mp3"])
			require.NoError(t, store.Close())
			if corrupt {
				_, err := destination.Create(ctx, "a file.mp3", strings.NewReader("corrupted"))
				require.NoError(t, err)
			}
			store, _, err = mgmtstore.Open(ctx, path)
			require.NoError(t, err)
			defer store.Close()
			target.fail = ""
			result, err := archive.Migrate(ctx, source, target, store, "migration-1", nil)
			require.NoError(t, err)
			require.Len(t, result, 3)
			wantCopies := 1
			if corrupt {
				wantCopies = 2
			}
			assert.Equal(t, wantCopies, target.copies["a file.mp3"])
			after, err := archive.Inventory(ctx, source, nil)
			require.NoError(t, err)
			assert.Equal(t, before, after, "source is retained byte for byte")
			for _, object := range result {
				checksum, size, err := archive.Checksum(ctx, destination, object.Name)
				require.NoError(t, err)
				assert.Equal(t, object.SHA256, checksum)
				assert.Equal(t, object.Size, size)
			}
		})
	}
}

func TestMigrationRefusesUnrelatedDestinationCollision(t *testing.T) {
	ctx := t.Context()
	source, _ := fs.NewLocal(t.TempDir(), false)
	target, _ := fs.NewLocal(t.TempDir(), false)
	_, err := source.Create(ctx, "episode.mp3", strings.NewReader("source"))
	require.NoError(t, err)
	_, err = target.Create(ctx, "episode.mp3", strings.NewReader("unrelated destination"))
	require.NoError(t, err)
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer store.Close()
	_, err = archive.Migrate(ctx, source, target, store, "migration-1", nil)
	require.ErrorContains(t, err, "different object")
	data, err := os.ReadFile(filepath.Join(target.RootDir(), "episode.mp3"))
	require.NoError(t, err)
	assert.Equal(t, "unrelated destination", string(data))
}
