package feed

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateID(t *testing.T) {
	valid := []string{"news", "news.daily", "my show", "any_feed-ID", "Show 2 (2026)", "café"}
	for _, id := range valid {
		assert.NoError(t, ValidateID(id), id)
	}
	invalid := []string{
		"", ".", "..", "../escape", `..\escape`, "a/b", `a\b`, "a\x00b", "a\nb", "a\tb",
		".hidden", "show.", " show", "show ", "a..b", "C:/escape", "show:1", "a*b",
	}
	for _, id := range invalid {
		assert.Error(t, ValidateID(id), id)
	}
}

func TestValidateExtension(t *testing.T) {
	for _, ext := range []string{"m4a", "mp4", "MP3", "aac", "opus", "webm2"} {
		assert.NoError(t, ValidateExtension(ext), ext)
	}
	for _, ext := range []string{"", ".", "..", "../m4a", "m4a/../../x", `m4a\x`, "m 4a", "m4a.x", "m4a\x00x"} {
		assert.Error(t, ValidateExtension(ext), ext)
	}
}
