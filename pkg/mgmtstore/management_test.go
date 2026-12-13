package mgmtstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImportWritesFeedsAndSettingsOnce(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	imported, err := s.Imported(ctx)
	require.NoError(t, err)
	assert.False(t, imported)
	_, ok, err := s.Settings(ctx)
	require.NoError(t, err)
	assert.False(t, ok, "no settings before the first import")

	feeds := []ImportedFeed{{ID: "a", Settings: "a1", Raw: "a1", Present: []string{"url"}}}
	require.NoError(t, s.Import(ctx, "config.toml", feeds, "[cleanup]\nkeep_last = 3\n"))
	assert.ErrorIs(t, s.Import(ctx, "config.toml", feeds, ""), ErrAlreadyImported)

	imported, err = s.Imported(ctx)
	require.NoError(t, err)
	assert.True(t, imported)
	settings, ok, err := s.Settings(ctx)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, SettingsRecord{Settings: "[cleanup]\nkeep_last = 3\n", Imported: "[cleanup]\nkeep_last = 3\n", Revision: 1}, settings)
}

func TestSaveManagementKeepsImportRecords(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	feeds := []ImportedFeed{{ID: "a", Settings: "a1", Raw: "a-raw"}, {ID: "b", Settings: "b1", Raw: "b-raw"}}
	require.NoError(t, s.Import(ctx, "config.toml", feeds, "s1"))

	edited := "s2"
	require.NoError(t, s.SaveManagement(ctx, ManagementChanges{
		Upsert:   []FeedSettings{{ID: "a", Settings: "a2"}, {ID: "c", Settings: "c1"}},
		Remove:   []string{"b"},
		Settings: &edited,
	}))

	stored, err := s.Feeds(ctx)
	require.NoError(t, err)
	assert.Equal(t, []FeedRecord{{ID: "a", Settings: "a2", Revision: 2}, {ID: "c", Settings: "c1", Revision: 1}}, stored)

	records, err := s.ImportRecords(ctx)
	require.NoError(t, err)
	require.Contains(t, records, "a")
	assert.Equal(t, "a-raw", records["a"].Raw, "an edit keeps what the file said")
	assert.Equal(t, int64(1), records["a"].Revision, "so the edit shows as a change since the import")
	assert.NotContains(t, records, "c", "a feed created in the editor has no import record")
	assert.NotContains(t, records, "b")

	settings, _, err := s.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, SettingsRecord{Settings: "s2", Imported: "s1", Revision: 2}, settings)
}

func TestReimportWithoutRemovalsKeepsFeedsAndChecksSettingsRevision(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.NoError(t, s.Import(ctx, "config.toml", []ImportedFeed{{ID: "a", Settings: "a1"}, {ID: "b", Settings: "b1"}}, "s1"))

	stale := "s-stale"
	err = s.ApplyReimport(ctx, "config.toml", ReimportChanges{Settings: &stale, ExpectedSettings: 7})
	assert.ErrorIs(t, err, ErrRevisionConflict)

	next := "s2"
	require.NoError(t, s.ApplyReimport(ctx, "config.toml", ReimportChanges{
		Upsert:           []ImportedFeed{{ID: "a", Settings: "a2"}},
		Expected:         map[string]int64{"a": 1},
		Settings:         &next,
		ExpectedSettings: 1,
	}))
	stored, err := s.Feeds(ctx)
	require.NoError(t, err)
	assert.Len(t, stored, 2, "a re-import without confirmed removals only adds and updates")
	settings, _, err := s.Settings(ctx)
	require.NoError(t, err)
	assert.Equal(t, SettingsRecord{Settings: "s2", Imported: "s2", Revision: 2}, settings)
}

func TestReimportRemovesOnlyFeedsAtTheirPreviewedRevision(t *testing.T) {
	ctx := context.Background()
	s, err := openTest(filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	require.NoError(t, s.Import(ctx, "config.toml", []ImportedFeed{{ID: "a", Settings: "a1"}, {ID: "b", Settings: "b1"}, {ID: "c", Settings: "c1"}}, "s1"))

	for name, changes := range map[string]ReimportChanges{
		"stale revision":    {Remove: []string{"b"}, Expected: map[string]int64{"b": 2}},
		"no revision":       {Remove: []string{"b"}},
		"already gone":      {Remove: []string{"z"}, Expected: map[string]int64{"z": 1}},
		"stale beside good": {Upsert: []ImportedFeed{{ID: "a", Settings: "a2"}}, Remove: []string{"b"}, Expected: map[string]int64{"a": 1, "b": 9}},
	} {
		assert.ErrorIs(t, s.ApplyReimport(ctx, "config.toml", changes), ErrRevisionConflict, name)
		assert.Equal(t, []string{"a", "b", "c"}, feedIDs(t, s), "%s: nothing is written", name)
	}

	require.NoError(t, s.ApplyReimport(ctx, "config.toml", ReimportChanges{Remove: []string{"b", "c"}, Expected: map[string]int64{"b": 1, "c": 1}}))
	assert.Equal(t, []string{"a"}, feedIDs(t, s))
	records, err := s.ImportRecords(ctx)
	require.NoError(t, err)
	assert.NotContains(t, records, "b", "the import record goes with the feed")
}
