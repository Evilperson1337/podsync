package logbuf

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func add(b *Buffer, level, message string, fields map[string]interface{}) {
	b.Add(time.Now(), level, message, fields)
}

func TestBufferKeepsNewestEntriesInOrder(t *testing.T) {
	b := New(5)
	for i := 1; i <= 8; i++ {
		add(b, "info", fmt.Sprintf("event %d", i), nil)
	}
	result := b.Query(Query{})
	require.Len(t, result.Entries, 5, "the buffer is bounded")
	assert.Equal(t, "event 4", result.Entries[0].Message)
	assert.Equal(t, "event 8", result.Entries[4].Message)
	assert.EqualValues(t, 4, result.Oldest)
	assert.EqualValues(t, 8, result.Newest)
	assert.Equal(t, 5, result.Buffered)
	for i, e := range result.Entries {
		assert.EqualValues(t, i+4, e.Seq, "sequence numbers keep counting past evictions")
	}
}

func TestQueryFilters(t *testing.T) {
	b := New(0)
	add(b, "debug", "decoding", map[string]interface{}{"feed_id": "alpha"})
	add(b, "info", "Signature match found", map[string]interface{}{"feed_id": "alpha", "episode_id": "ep1"})
	add(b, "warning", "SponsorBlock request failed", map[string]interface{}{"feed_id": "beta", "error": "timeout"})
	add(b, "error", "feed update failed", map[string]interface{}{"feed_id": "beta"})

	messages := func(q Query) []string {
		entries := b.Query(q).Entries
		out := make([]string, 0, len(entries))
		for _, e := range entries {
			out = append(out, e.Message)
		}
		return out
	}
	assert.Len(t, messages(Query{}), 4)
	assert.Equal(t, []string{"SponsorBlock request failed", "feed update failed"}, messages(Query{Level: "warning"}), "a level shows that level and worse")
	assert.Equal(t, []string{"feed update failed"}, messages(Query{Level: "error"}))
	assert.Equal(t, []string{"Signature match found"}, messages(Query{Text: "SIGNATURE"}), "text is case-insensitive")
	assert.Equal(t, []string{"SponsorBlock request failed"}, messages(Query{Text: "timeout"}), "text also searches field values")
	assert.Equal(t, []string{"decoding", "Signature match found"}, messages(Query{Field: map[string]string{"feed_id": "alpha"}}))
	assert.Empty(t, messages(Query{Text: "nothing like this"}))
}

func TestQueryPaging(t *testing.T) {
	b := New(0)
	for i := 1; i <= 10; i++ {
		add(b, "info", fmt.Sprintf("event %d", i), nil)
	}
	page := b.Query(Query{Limit: 3})
	require.Len(t, page.Entries, 3)
	assert.Equal(t, "event 8", page.Entries[0].Message)
	assert.True(t, page.More)

	older := b.Query(Query{Limit: 3, Before: page.Entries[0].Seq})
	assert.Equal(t, "event 5", older.Entries[0].Message)
	assert.Equal(t, "event 7", older.Entries[2].Message)
	assert.True(t, older.More)

	oldest := b.Query(Query{Limit: 3, Before: older.Entries[0].Seq})
	assert.Equal(t, "event 2", oldest.Entries[0].Message)
	last := b.Query(Query{Before: oldest.Entries[0].Seq})
	require.Len(t, last.Entries, 1)
	assert.False(t, last.More)

	newer := b.Query(Query{Since: 8})
	require.Len(t, newer.Entries, 2, "polling with the newest seen sequence returns only what is new")
	assert.Equal(t, "event 9", newer.Entries[0].Message)
	assert.Empty(t, b.Query(Query{Since: 10}).Entries)
}

func TestSensitiveFieldsAndLongTextAreCut(t *testing.T) {
	b := New(0)
	add(b, "info", strings.Repeat("x", 5000), map[string]interface{}{
		"api_key": "AIza-secret", "cookies_file": "/x/cookies.txt", "Authorization": "Bearer abc", "feed_id": "alpha", "note": strings.Repeat("y", 900),
	})
	e := b.Query(Query{}).Entries[0]
	assert.LessOrEqual(t, len(e.Message), maxMessage+4)
	assert.Equal(t, "***", e.Fields["api_key"])
	assert.Equal(t, "***", e.Fields["cookies_file"])
	assert.Equal(t, "***", e.Fields["Authorization"])
	assert.Equal(t, "alpha", e.Fields["feed_id"])
	assert.LessOrEqual(t, len(e.Fields["note"]), maxFieldValue+4)
	assert.Empty(t, b.Query(Query{Text: "AIza-secret"}).Entries, "a redacted value cannot be searched for")
}

func TestSanitizesMessagesAndFieldValues(t *testing.T) {
	b := New(0)
	add(b, "info", `Get "https://api.example/videos?key=SYNTHETIC-MSG-SECRET&part=id": 403`, map[string]interface{}{
		"source_url": "https://youtube.example/channel?key=SYNTHETIC-SOURCE-SECRET",
		"media_url":  "https://cdn.example/v?id=1&token=SYNTHETIC-MEDIA-SECRET",
		"error":      fmt.Errorf(`Get "https://api.example/x?key=SYNTHETIC-ERROR-SECRET": 500`),
		"api_key":    "SYNTHETIC-FIELD-SECRET",
		"note":       "Authorization: Bearer SYNTHETIC-BEARER-SECRET",
	})
	e := b.Query(Query{}).Entries[0]
	for _, secret := range []string{"SYNTHETIC-MSG-SECRET", "SYNTHETIC-SOURCE-SECRET", "SYNTHETIC-MEDIA-SECRET", "SYNTHETIC-ERROR-SECRET", "SYNTHETIC-FIELD-SECRET", "SYNTHETIC-BEARER-SECRET"} {
		assert.NotContains(t, e.Message, secret)
		for _, value := range e.Fields {
			assert.NotContains(t, value, secret)
		}
		assert.Empty(t, b.Query(Query{Text: secret}).Entries, "redacted text cannot be searched")
	}
	assert.Equal(t, "***", e.Fields["api_key"])
	assert.Contains(t, e.Message, "https://api.example/videos?…")
	assert.Contains(t, e.Fields["source_url"], "https://youtube.example/channel?…")
	assert.Contains(t, e.Fields["error"], "https://api.example/x?…")
	assert.Contains(t, e.Fields["note"], "Authorization: ***")
}

func TestHookCapturesLogrusEntries(t *testing.T) {
	b := New(0)
	logger := logrus.New()
	logger.SetOutput(&strings.Builder{})
	logger.AddHook(b)
	logger.WithField("feed_id", "alpha").Warn("heads up")
	e := b.Query(Query{}).Entries
	require.Len(t, e, 1)
	assert.Equal(t, "warning", e[0].Level)
	assert.Equal(t, "heads up", e[0].Message)
	assert.Equal(t, "alpha", e[0].Fields["feed_id"])
}
