package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var updateFeedSchema = flag.Bool("update-feed-schema", false, "rewrite services/webui/testdata/feed-schema.json")

// feedSchemaFixture is the copy of a feed's schema that the interface's tests read
// (services/webui/feed-settings_test.js checks that Feed configuration edits every option in it).
var feedSchemaFixture = filepath.Join("..", "..", "services", "webui", "testdata", "feed-schema.json")

// TestFeedSchemaFixtureIsCurrent fails when a feed option is added, removed or changed without
// updating the interface's copy, so a new option reaches the interface's completeness test.
func TestFeedSchemaFixtureIsCurrent(t *testing.T) {
	feeds := configSchema().Properties["feeds"]
	require.NotNil(t, feeds)
	want, err := json.MarshalIndent(map[string]interface{}{"properties": map[string]interface{}{"feeds": feeds}}, "", "  ")
	require.NoError(t, err)
	want = append(want, '\n')

	if *updateFeedSchema {
		require.NoError(t, os.WriteFile(feedSchemaFixture, want, 0o644))
	}
	got, err := os.ReadFile(feedSchemaFixture)
	require.NoError(t, err, "run: go test ./cmd/podsync -run TestFeedSchemaFixtureIsCurrent -update-feed-schema")
	require.Equal(t, string(want), string(got), "the feed schema changed; run: go test ./cmd/podsync -run TestFeedSchemaFixtureIsCurrent -update-feed-schema, then handle the option in services/webui/feed-settings.js")
}
