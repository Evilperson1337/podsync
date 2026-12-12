package update

import (
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
)

type metadataFields struct {
	title, description, summary, artwork, author string
}

func snapshotMetadata(episodes []*model.Episode) map[string]metadataFields {
	result := make(map[string]metadataFields, len(episodes))
	for _, e := range episodes {
		if e != nil {
			if _, exists := result[e.ID]; !exists {
				result[e.ID] = metadataFields{e.Title, e.Description, e.Summary, e.Thumbnail, e.Author}
			}
		}
	}
	return result
}

// reviewCandidates records changed RSS fields and restores the builder's values before sync writes
// them. Unreviewed RSS fields such as season and episode number keep their existing behavior.
func reviewCandidates(feedID string, source map[string]metadataFields, episodes []*model.Episode) ([]string, []mgmtstore.Review) {
	var matched []string
	var result []mgmtstore.Review
	seen := map[string]bool{}
	for _, e := range episodes {
		if e == nil || e.MetadataSource != "rss" {
			continue
		}
		before, ok := source[e.ID]
		if !ok {
			continue
		}
		if seen[e.ID] {
			e.Title, e.Description, e.Summary, e.Thumbnail, e.Author = before.title, before.description, before.summary, before.artwork, before.author
			continue
		}
		seen[e.ID] = true
		matched = append(matched, e.ID)
		target := override.Target{FeedID: feedID, EpisodeID: e.ID}
		values := []struct {
			field            override.Field
			source, proposed string
		}{
			{override.FieldTitle, before.title, e.Title},
			{override.FieldDescription, before.description, e.Description},
			{override.FieldArtwork, before.artwork, e.Thumbnail},
			{override.FieldAuthor, before.author, e.Author},
		}
		for _, value := range values {
			if value.proposed == "" || value.proposed == value.source {
				continue
			}
			_, cleaned, err := override.Parse(target, string(value.field), value.proposed)
			if err != nil || cleaned == value.source {
				continue
			}
			result = append(result, mgmtstore.Review{Target: target, Field: value.field, SourceValue: value.source, CandidateValue: cleaned})
		}
		e.Title, e.Description, e.Summary, e.Thumbnail, e.Author = before.title, before.description, before.summary, before.artwork, before.author
	}
	return matched, result
}
