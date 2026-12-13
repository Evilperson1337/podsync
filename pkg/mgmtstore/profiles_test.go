package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openProfileStore(t *testing.T) *Store {
	t.Helper()
	store, _, err := openWith(context.Background(), filepath.Join(t.TempDir(), "management.db"), fixedClock())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func TestAudioProfileCRUDChecksNameAndRevision(t *testing.T) {
	ctx := context.Background()
	store := openProfileStore(t)

	talk, err := store.CreateAudioProfile(ctx, "  Talk shows ", []byte(`{"silence":{"enabled":true}}`))
	require.NoError(t, err)
	assert.Equal(t, "Talk shows", talk.Name)
	assert.Equal(t, int64(1), talk.Revision)
	assert.JSONEq(t, `{"silence":{"enabled":true}}`, string(talk.Settings))
	_, err = store.CreateAudioProfile(ctx, "talk SHOWS", []byte(`{}`))
	assert.ErrorIs(t, err, ErrProfileExists, "names are unique regardless of case")
	_, err = store.CreateAudioProfile(ctx, " ", []byte(`{}`))
	assert.Error(t, err)
	music, err := store.CreateAudioProfile(ctx, "Music", []byte(`{}`))
	require.NoError(t, err)

	list, err := store.AudioProfiles(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, []string{"Music", "Talk shows"}, []string{list[0].Name, list[1].Name})

	edited, err := store.UpdateAudioProfile(ctx, talk.ID, 1, "Talk", []byte(`{"silence":{"enabled":false}}`))
	require.NoError(t, err)
	assert.Equal(t, int64(2), edited.Revision)
	assert.Equal(t, "Talk", edited.Name)
	_, err = store.UpdateAudioProfile(ctx, talk.ID, 1, "Talk", []byte(`{}`))
	assert.ErrorIs(t, err, ErrProfileChanged, "a stale revision is refused")
	_, err = store.UpdateAudioProfile(ctx, talk.ID, 2, "music", []byte(`{}`))
	assert.ErrorIs(t, err, ErrProfileExists)
	_, err = store.UpdateAudioProfile(ctx, 999, 1, "Gone", []byte(`{}`))
	assert.ErrorIs(t, err, ErrProfileNotFound)

	require.NoError(t, store.DeleteAudioProfile(ctx, music.ID))
	assert.ErrorIs(t, store.DeleteAudioProfile(ctx, music.ID), ErrProfileNotFound)
	_, err = store.AudioProfile(ctx, music.ID)
	assert.ErrorIs(t, err, ErrProfileNotFound)
}

func TestFeedProfileIsProvenanceThatFollowsTheProfile(t *testing.T) {
	ctx := context.Background()
	store := openProfileStore(t)
	require.NoError(t, store.SaveManagement(ctx, ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	profile, err := store.CreateAudioProfile(ctx, "Talk", []byte(`{}`))
	require.NoError(t, err)

	_, ok, err := store.FeedProfile(ctx, "show")
	require.NoError(t, err)
	assert.False(t, ok)
	require.NoError(t, store.RecordFeedProfile(ctx, "show", profile))
	assert.Error(t, store.RecordFeedProfile(ctx, "missing", profile), "provenance needs a stored feed")

	_, err = store.UpdateAudioProfile(ctx, profile.ID, 1, "Talk radio", []byte(`{"silence":{"enabled":true}}`))
	require.NoError(t, err)
	got, ok, err := store.FeedProfile(ctx, "show")
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "Talk radio", got.ProfileName, "the current name is shown")
	assert.Equal(t, int64(1), got.CopiedRevision)
	assert.Equal(t, int64(2), got.ProfileRevision, "the feed can tell the profile moved on")
	assert.NotEmpty(t, got.CopiedAt)

	require.NoError(t, store.DeleteAudioProfile(ctx, profile.ID))
	_, ok, err = store.FeedProfile(ctx, "show")
	require.NoError(t, err)
	assert.False(t, ok, "deleting the profile drops only the provenance")
	feeds, err := store.Feeds(ctx)
	require.NoError(t, err)
	require.Len(t, feeds, 1, "the feed itself stays")
}

func TestMigrationAddsProfilesToAnExistingStore(t *testing.T) {
	ctx := context.Background()
	migrations, err := loadMigrations()
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "management.db")
	older, err := openDB(path, fixedClock())
	require.NoError(t, err)
	_, err = older.migrate(ctx, migrations[:11])
	require.NoError(t, err)
	require.NoError(t, older.SaveManagement(ctx, ManagementChanges{Upsert: []FeedSettings{{ID: "show", Settings: "url = 'https://example.com/show'"}}}))
	assert.False(t, tableExists(t, older.db(), "audio_profiles"))
	require.NoError(t, older.Close())

	store, backups, err := openWith(ctx, path, fixedClock())
	require.NoError(t, err)
	defer store.Close()
	assert.Len(t, backups, len(migrations)-11, "each pending migration is backed up first")
	assert.True(t, tableExists(t, store.db(), "audio_profiles"))
	assert.True(t, tableExists(t, store.db(), "feed_profiles"))
	profile, err := store.CreateAudioProfile(ctx, "Talk", []byte(`{}`))
	require.NoError(t, err)
	require.NoError(t, store.RecordFeedProfile(ctx, "show", profile))
	require.NoError(t, store.SaveManagement(ctx, ManagementChanges{Remove: []string{"show"}}))
	var left int
	require.NoError(t, store.db().QueryRow(`SELECT COUNT(*) FROM feed_profiles`).Scan(&left))
	assert.Zero(t, left, "removing a feed removes its provenance")
}
