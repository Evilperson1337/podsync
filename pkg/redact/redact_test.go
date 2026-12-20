package redact

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTextRedactsURLQueriesAndSecretValues(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"GET https://api.example/v?key=SECRET&part=id failed", "GET https://api.example/v?… failed"},
		{"https://user:pass@example.com/feed", "https://***@example.com/feed"},
		{"Authorization: Bearer SECRET-TOKEN", "Authorization: ***"},
		{"Cookie: session=SECRET-COOKIE", "Cookie: ***"},
		{"password=SECRET-PASSWORD", "password=***"},
		{"api_key: SECRET-API-KEY", "api_key: ***"},
		{"Bearer SECRET-BEARER", "Bearer ***"},
	}
	for _, tc := range cases {
		got := Text(tc.in)
		assert.Equal(t, tc.want, got, tc.in)
		assert.NotContains(t, got, "SECRET")
	}
}

func TestArgumentsRedactSecretFlagsAndURLs(t *testing.T) {
	got := Arguments([]string{
		"yt-dlp", "--format", "bestaudio",
		"--password", "SECRET-PASSWORD",
		"--username=***",
		"--api-key=SECRET-API-KEY",
		"--add-header", "Authorization: Bearer SECRET-TOKEN",
		"https://video.example/watch?v=abc&key=SECRET-QUERY",
	})
	assert.Equal(t, []string{
		"yt-dlp", "--format", "bestaudio",
		"--password", "***",
		"--username=***",
		"--api-key=***",
		"--add-header", "Authorization: ***",
		"https://video.example/watch?…",
	}, got)
	for _, arg := range got {
		assert.NotContains(t, arg, "SECRET")
	}
}
