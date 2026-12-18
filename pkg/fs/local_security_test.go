package fs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalRejectsUnsafeStorageNames(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	require.NoError(t, os.MkdirAll(root, 0o755))
	secret := filepath.Join(parent, "secret.txt")
	require.NoError(t, os.WriteFile(secret, []byte("outside-secret"), 0o600))
	outsideTarget := filepath.Join(parent, "pwn.txt")

	storage, err := NewLocal(root, false)
	require.NoError(t, err)

	unsafe := []string{
		"../secret.txt",
		"a/../../secret.txt",
		"a/../secret.txt",
		"../pwn.txt",
		`..\secret.txt`,
		`news\..\..\secret.txt`,
		`\\server\share\secret.txt`,
		"/etc/passwd",
		"/" + strings.TrimPrefix(secret, string(filepath.Separator)),
		"C:/Windows/win.ini",
		`C:\Windows\win.ini`,
		"a/./b",
		"a//b",
		"a/",
		".",
		"..",
		"",
		"bad\x00name",
		"bad\nname",
		"a:b",
	}
	for _, name := range unsafe {
		t.Run(name, func(t *testing.T) {
			_, err := storage.Open(name)
			assert.Error(t, err, "Open must reject %q", name)
			_, err = storage.Size(testCtx, name)
			assert.Error(t, err, "Size must reject %q", name)
			err = storage.Delete(testCtx, name)
			assert.Error(t, err, "Delete must reject %q", name)
			_, err = storage.BeginPublish(testCtx, name)
			assert.Error(t, err, "BeginPublish must reject %q", name)
		})
	}

	data, err := os.ReadFile(secret)
	require.NoError(t, err)
	assert.Equal(t, "outside-secret", string(data), "outside files are untouched")
	_, err = os.Stat(outsideTarget)
	assert.True(t, os.IsNotExist(err), "no file is created outside the storage root")
}

func TestLocalKeepsValidNestedNamesAndSpaces(t *testing.T) {
	root := t.TempDir()
	storage, err := NewLocal(root, false)
	require.NoError(t, err)

	for _, name := range []string{
		"My Show/Episode 1.mp3",
		"news/season 2/episode 10.mp3",
		"show/épisode.mp3",
	} {
		written, err := storage.Create(testCtx, name, bytes.NewBufferString("content"))
		require.NoError(t, err, name)
		assert.EqualValues(t, len("content"), written, name)

		size, err := storage.Size(testCtx, name)
		require.NoError(t, err, name)
		assert.EqualValues(t, len("content"), size, name)

		file, err := storage.Open(name)
		require.NoError(t, err, name)
		info, err := file.Stat()
		require.NoError(t, err, name)
		assert.False(t, info.IsDir(), name)
		require.NoError(t, file.Close())

		require.NoError(t, storage.Delete(testCtx, name), name)
		_, err = os.Stat(filepath.Join(root, filepath.FromSlash(name)))
		assert.True(t, os.IsNotExist(err), name)
	}
}

func TestLocalDoesNotServeDirectories(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "news"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "news", "e1.mp3"), []byte("audio"), 0o600))
	storage, err := NewLocal(root, false)
	require.NoError(t, err)

	_, err = storage.Open("news")
	assert.Error(t, err, "Open must not expose a directory listing")
}

func TestLocalSymlinkCannotEscapeRoot(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	require.NoError(t, os.MkdirAll(root, 0o755))
	outside := filepath.Join(parent, "outside")
	require.NoError(t, os.MkdirAll(outside, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside-secret"), 0o600))

	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "secret-link")); err != nil {
		t.Skipf("file symbolic links are not available: %v", err)
	}
	storage, err := NewLocal(root, false)
	require.NoError(t, err)

	_, err = storage.Open("escape/secret.txt")
	assert.Error(t, err, "Open must not follow a symlink out of the root")
	_, err = storage.Size(testCtx, "escape/secret.txt")
	assert.Error(t, err, "Size must not follow a symlink out of the root")
	_, err = storage.Open("secret-link")
	assert.Error(t, err, "Open must not follow a file symlink out of the root")
	assert.Error(t, storage.Delete(testCtx, "escape/secret.txt"))
	_, err = storage.BeginPublish(testCtx, "escape/pwn.txt")
	assert.Error(t, err, "BeginPublish must not write through a symlink out of the root")

	data, err := os.ReadFile(filepath.Join(outside, "secret.txt"))
	require.NoError(t, err)
	assert.Equal(t, "outside-secret", string(data))
	_, err = os.Stat(filepath.Join(outside, "pwn.txt"))
	assert.True(t, os.IsNotExist(err))
}
