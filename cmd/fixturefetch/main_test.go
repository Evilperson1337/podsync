package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScrubFixtureKeepsJSONDataScripts(t *testing.T) {
	input := `<script src="app.js"></script><script>track()</script>` +
		`<rum-videos-grid><script type="application/json">{"items":[]}</script></rum-videos-grid>` +
		`<div data-ts="1790683780">x</div>`

	got := string(scrubFixture([]byte(input)))

	assert.NotContains(t, got, "app.js")
	assert.NotContains(t, got, "track()")
	assert.Contains(t, got, `<script type="application/json">{"items":[]}</script>`)
	assert.NotContains(t, got, "1790683780")
}
