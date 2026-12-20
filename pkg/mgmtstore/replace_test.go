package mgmtstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func feedIDs(t *testing.T, s *Store) []string {
	t.Helper()
	feeds, err := s.Feeds(context.Background())
	require.NoError(t, err)
	ids := make([]string, 0, len(feeds))
	for _, f := range feeds {
		ids = append(ids, f.ID)
	}
	return ids
}

// storeWithFeeds writes a closed database at path holding the given feeds.
func storeWithFeeds(t *testing.T, path string, ids ...string) {
	t.Helper()
	s, err := openTest(path)
	require.NoError(t, err)
	feeds := make([]ImportedFeed, 0, len(ids))
	for _, id := range ids {
		feeds = append(feeds, ImportedFeed{ID: id, Settings: `url = "https://example.com/` + id + `"`})
	}
	require.NoError(t, s.Import(context.Background(), "test", feeds, ""))
	require.NoError(t, s.Close())
}

func TestReplaceSwapsTheDatabaseWhileItIsClosed(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "management.db")
	other := filepath.Join(dir, "other.db")
	storeWithFeeds(t, live, "live")
	storeWithFeeds(t, other, "restored")
	s, err := openTest(live)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	require.Equal(t, []string{"live"}, feedIDs(t, s))

	err = s.Replace(context.Background(), func(path string) error {
		assert.Equal(t, live, path)
		assert.True(t, s.Replacing())
		_, err := s.Feeds(context.Background())
		assert.Error(t, err, "nothing reaches the database while it is being replaced")
		for _, suffix := range []string{"-wal", "-shm"} {
			_ = os.Remove(path + suffix)
		}
		return os.Rename(other, path)
	})
	require.NoError(t, err)
	assert.False(t, s.Replacing())
	assert.Equal(t, []string{"restored"}, feedIDs(t, s))
}

func TestReplaceReopensTheOldDatabaseWhenTheSwapFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "management.db")
	storeWithFeeds(t, path, "live")
	s, err := openTest(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	failure := errors.New("swap failed")
	err = s.Replace(context.Background(), func(string) error { return failure })
	assert.ErrorIs(t, err, failure)
	assert.Equal(t, []string{"live"}, feedIDs(t, s))
}

func TestReplaceReopensAfterOperationCancellation(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "management.db")
	other := filepath.Join(dir, "replacement.db")
	storeWithFeeds(t, live, "before")
	storeWithFeeds(t, other, "after")
	store, err := openTest(live)
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	require.NoError(t, store.Replace(ctx, func(path string) error {
		if err := os.Rename(other, path); err != nil {
			return err
		}
		cancel()
		return nil
	}))
	assert.False(t, store.Replacing())
	assert.Equal(t, []string{"after"}, feedIDs(t, store))
}

func TestReplaceRacesWithReaders(t *testing.T) {
	dir := t.TempDir()
	live := filepath.Join(dir, "management.db")
	storeWithFeeds(t, live, "live")
	s, err := openTest(live)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	ctx := context.Background()
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
					// A read either succeeds against one whole database or fails while it is closed.
					if feeds, err := s.Feeds(ctx); err == nil {
						assert.Len(t, feeds, 1)
					}
				}
			}
		}()
	}
	for i := 0; i < 5; i++ {
		require.NoError(t, s.Replace(ctx, func(string) error { return nil }))
	}
	close(stop)
	readers.Wait()
	assert.Equal(t, []string{"live"}, feedIDs(t, s))
}
