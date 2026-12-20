package update

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
)

func TestItemLogFieldsRedactURLSecrets(t *testing.T) {
	fields := itemLogFields(
		&feed.Config{ID: "show", URL: "https://youtube.example/channel?key=SYNTHETIC-FEED-SECRET"},
		&model.Episode{ID: "ep-1", Title: "Episode", VideoURL: "https://video.example/watch?token=SYNTHETIC-VIDEO-SECRET"},
		"reason", "reason with https://example.example/?key=SYNTHETIC-REASON-SECRET", "automatic",
	)
	for key, value := range fields {
		text := fmt.Sprint(value)
		assert.NotContains(t, text, "SYNTHETIC-", "%s must be redacted", key)
	}
	assert.Contains(t, fields["source_url"], "https://youtube.example/channel?…")
	assert.Contains(t, fields["media_url"], "https://video.example/watch?…")
}
