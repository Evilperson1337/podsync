package ytdl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTempFileCloseRemovesDirectory verifies the behavior documented on tempFile.Close: closing
// removes the whole staging directory, not just the file handle, so Download's caller doesn't leak
// a temporary directory per episode.
func TestTempFileCloseRemovesDirectory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "episode.mp4")
	f, err := os.Create(path)
	require.NoError(t, err)

	tf := &tempFile{File: f, dir: dir}
	require.NoError(t, tf.Close())

	_, err = os.Stat(dir)
	assert.True(t, os.IsNotExist(err), "the containing directory must be removed")
}

// TestTempFileCloseReturnsFileCloseError confirms that an error closing the underlying file is
// still returned even though directory removal errors are only logged: the file-close error must
// not be masked by cleanup.
func TestTempFileCloseReturnsFileCloseError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "episode.mp4")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, f.Close()) // closing twice below must surface an error

	tf := &tempFile{File: f, dir: dir}
	assert.Error(t, tf.Close())
}
