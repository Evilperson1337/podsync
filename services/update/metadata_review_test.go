package update

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
)

func TestReviewCandidatesRestoreOnlyReviewableSourceFields(t *testing.T) {
	e := &model.Episode{ID: "ep", Title: "Source title", Description: "Source description", Summary: "Source summary", Thumbnail: "https://source.test/art.jpg", Author: "Source author", Season: 1}
	source := snapshotMetadata([]*model.Episode{e})
	e.Title, e.Description, e.Summary = "RSS title", "RSS description", "RSS summary"
	e.Thumbnail, e.Author, e.Season, e.MetadataSource = "https://rss.test/art.jpg", "RSS author", 2, "rss"
	matched, items := reviewCandidates("show", source, []*model.Episode{e})
	assert.Equal(t, []string{"ep"}, matched)
	require.Len(t, items, 4)
	fields := map[override.Field]string{}
	for _, item := range items {
		fields[item.Field] = item.CandidateValue
	}
	assert.Equal(t, "RSS title", fields[override.FieldTitle])
	assert.Equal(t, "RSS description", fields[override.FieldDescription])
	assert.Equal(t, "https://rss.test/art.jpg", fields[override.FieldArtwork])
	assert.Equal(t, "RSS author", fields[override.FieldAuthor])
	assert.Equal(t, "Source title", e.Title)
	assert.Equal(t, "Source description", e.Description)
	assert.Equal(t, "Source summary", e.Summary)
	assert.EqualValues(t, 2, e.Season, "other RSS metadata keeps its existing behavior")
}

func TestReviewCandidatesRestoreDuplicateEpisodeWithoutDuplicateProposal(t *testing.T) {
	first := &model.Episode{ID: "ep", Title: "Source title"}
	second := &model.Episode{ID: "ep", Title: "Source title"}
	source := snapshotMetadata([]*model.Episode{first, second})
	first.Title, second.Title = "RSS title", "RSS title"
	first.MetadataSource, second.MetadataSource = "rss", "rss"
	matched, items := reviewCandidates("show", source, []*model.Episode{first, second})
	assert.Equal(t, []string{"ep"}, matched)
	require.Len(t, items, 1)
	assert.Equal(t, "Source title", first.Title)
	assert.Equal(t, "Source title", second.Title)
}
