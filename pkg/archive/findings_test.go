package archive

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/fs"
)

func TestClassifyFindsMissingSharedProtectedStagedAndUnknownObjects(t *testing.T) {
	references := []Reference{
		{Name: "show.xml", Kind: ReferencePublication, FeedID: "show"},
		{Name: "podsync.opml", Kind: ReferenceOPML},
		{Name: "show/good-1.mp3", Kind: ReferenceMedia, FeedID: "show", EpisodeID: "good-1", Expected: true},
		{Name: "show/good-2.mp3", Kind: ReferenceMedia, FeedID: "show", EpisodeID: "good-2", Protected: true, Expected: true},
		{Name: "show/missing.mp3", Kind: ReferenceMedia, FeedID: "show", EpisodeID: "missing", Expected: true},
		{Name: "show/inner/e1.mp3", Kind: ReferenceMedia, FeedID: "show", EpisodeID: "e1", Expected: true},
		{Name: "show/inner/e1.mp3", Kind: ReferenceMedia, FeedID: "show/inner", EpisodeID: "inner", Expected: true},
	}
	index := NewIndex(references, []string{"show", "show/inner"})
	objects := []fs.Object{
		{Name: "podsync.opml", Size: 5}, {Name: "show.xml", Size: 5},
		{Name: "show/good-1.mp3", Size: 5}, {Name: "show/good-2.mp3", Size: 6},
		{Name: "show/inner/e1.mp3", Size: 7}, {Name: "show/staged.mp3.tmp-123456", Size: 8},
		{Name: "show/orphan.bin", Size: 9},
	}

	findings := index.Classify(objects, "")
	byKind := map[FindingKind][]Finding{}
	for _, finding := range findings {
		byKind[finding.Kind] = append(byKind[finding.Kind], finding)
	}
	require.Len(t, byKind[FindingMissing], 1)
	assert.Equal(t, "show/missing.mp3", byKind[FindingMissing][0].Name)
	require.Len(t, byKind[FindingProtected], 1)
	assert.Equal(t, "show/good-2.mp3", byKind[FindingProtected][0].Name)
	assert.Equal(t, int64(6), byKind[FindingProtected][0].Size)
	require.Len(t, byKind[FindingShared], 1)
	assert.Equal(t, "show/inner/e1.mp3", byKind[FindingShared][0].Name)
	assert.Contains(t, byKind[FindingShared][0].Reason, "more than one")
	require.Len(t, byKind[FindingStaged], 1)
	assert.Equal(t, "show/staged.mp3.tmp-123456", byKind[FindingStaged][0].Name)
	require.Len(t, byKind[FindingUnknown], 1)
	assert.Equal(t, "show/orphan.bin", byKind[FindingUnknown][0].Name)

	counts := CountFindings(findings)
	assert.Equal(t, 1, counts["missing"])
	assert.Equal(t, 1, counts["shared"])
	assert.Equal(t, 1, counts["protected"])
	assert.Equal(t, 1, counts["staged"])
	assert.Equal(t, 1, counts["unknown"])
	assert.Len(t, BlockingFindings(findings), 4, "missing media is reported but does not block deletion")

	feedFindings := index.Classify(objects, "show")
	assert.Equal(t, findingsForFeed(findings, "show"), findingsForFeed(feedFindings, "show"))
	assert.True(t, index.Shared("show/inner/e1.mp3"))
	assert.False(t, index.Shared("show/good-1.mp3"))
}

func findingsForFeed(findings []Finding, feedID string) []string {
	var names []string
	for _, finding := range findings {
		if finding.FeedID == feedID {
			names = append(names, string(finding.Kind)+":"+finding.Name)
		}
	}
	return names
}

func TestIsStagedMatchesLocalAndS3TemporaryNames(t *testing.T) {
	for _, name := range []string{"show/ep.mp3.tmp-123456", "show/ep.mp3.tmp-1734567890123456789", "staging/run-117.part"} {
		assert.True(t, IsStaged(name), name)
	}
	for _, name := range []string{"show/ep.mp3", "show/ep.tmp", "show/tmp-123.mp3"} {
		assert.False(t, IsStaged(name), name)
	}
}

func TestIndexTreatsOverlappingFeedNamespacesAsShared(t *testing.T) {
	index := NewIndex([]Reference{
		{Name: "show/inner/e1.mp3", Kind: ReferenceMedia, FeedID: "show/inner", EpisodeID: "e1", Expected: true},
	}, []string{"show", "show/inner"})
	assert.True(t, index.Shared("show/inner/e1.mp3"))
	findings := index.Classify([]fs.Object{{Name: "show/inner/e1.mp3", Size: 3}}, "show")
	found := false
	for _, finding := range findings {
		if finding.Kind == FindingShared && finding.Name == "show/inner/e1.mp3" {
			found = true
		}
	}
	assert.True(t, found, "an object under two feed namespaces is shared")
}
