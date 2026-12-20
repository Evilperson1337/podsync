package fs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/errors"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var (
	testCtx = context.Background()
)

func TestNewLocal(t *testing.T) {
	local, err := NewLocal("", false)
	assert.NoError(t, err)
	assert.NotNil(t, local)
}

func TestLocal_Create(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "")
	assert.NoError(t, err)

	stor, err := NewLocal(tmpDir, false)
	assert.NoError(t, err)

	written, err := stor.Create(testCtx, "1/test", bytes.NewBuffer([]byte{1, 5, 7, 8, 3}))
	assert.NoError(t, err)
	assert.EqualValues(t, 5, written)

	stat, err := os.Stat(filepath.Join(tmpDir, "1", "test"))
	assert.NoError(t, err)
	assert.EqualValues(t, 5, stat.Size())
}

func TestLocal_Size(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "")
	assert.NoError(t, err)

	defer os.RemoveAll(tmpDir)

	stor, err := NewLocal(tmpDir, false)
	assert.NoError(t, err)

	_, err = stor.Create(testCtx, "1/test", bytes.NewBuffer([]byte{1, 5, 7, 8, 3}))
	assert.NoError(t, err)

	sz, err := stor.Size(testCtx, "1/test")
	assert.NoError(t, err)
	assert.EqualValues(t, 5, sz)
}

func TestLocal_NoSize(t *testing.T) {
	stor, err := NewLocal("", false)
	assert.NoError(t, err)

	_, err = stor.Size(testCtx, "1/test")
	assert.True(t, os.IsNotExist(err))
}

func TestLocal_Delete(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "")
	assert.NoError(t, err)

	stor, err := NewLocal(tmpDir, false)
	assert.NoError(t, err)

	_, err = stor.Create(testCtx, "1/test", bytes.NewBuffer([]byte{1, 5, 7, 8, 3}))
	assert.NoError(t, err)

	err = stor.Delete(testCtx, "1/test")
	assert.NoError(t, err)

	_, err = stor.Size(testCtx, "1/test")
	assert.True(t, os.IsNotExist(err))

	_, err = os.Stat(filepath.Join(tmpDir, "1", "test"))
	assert.True(t, os.IsNotExist(err))

	err = stor.Delete(testCtx, "1/test")
	assert.True(t, errors.Is(err, os.ErrNotExist))
}

func TestLocalBeginPublishCommitAndAbort(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "")
	assert.NoError(t, err)
	stor, err := NewLocal(tmpDir, false)
	assert.NoError(t, err)

	session, err := stor.BeginPublish(testCtx, "1/test")
	assert.NoError(t, err)
	_, err = session.Write([]byte("abc"))
	assert.NoError(t, err)
	size, err := session.Commit(testCtx)
	assert.NoError(t, err)
	assert.EqualValues(t, 3, size)

	data, err := os.ReadFile(filepath.Join(tmpDir, "1", "test"))
	assert.NoError(t, err)
	assert.Equal(t, "abc", string(data))

	session, err = stor.BeginPublish(testCtx, "1/abort")
	assert.NoError(t, err)
	_, err = session.Write([]byte("abc"))
	assert.NoError(t, err)
	assert.NoError(t, session.Abort())
	_, err = os.Stat(filepath.Join(tmpDir, "1", "abort"))
	assert.True(t, os.IsNotExist(err))
}

func TestLocalRejectsEscapingNames(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(filepath.Dir(root), "outside-secret.txt")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0600))
	stor, err := NewLocal(root, false)
	require.NoError(t, err)

	for _, name := range []string{"../outside-secret.txt", "feed/../../outside-secret.txt", `..\outside-secret.txt`, "/outside-secret.txt", `feed\..\outside-secret.txt`, "feed/\x00x"} {
		_, err := stor.Open("/" + name)
		assert.Error(t, err, name)
		_, err = stor.Open(name)
		assert.Error(t, err, name)
		_, err = stor.BeginPublish(testCtx, name)
		assert.Error(t, err, name)
		assert.Error(t, stor.Delete(testCtx, name), name)
	}
	data, err := os.ReadFile(outside)
	require.NoError(t, err)
	assert.Equal(t, "secret", string(data), "outside files are never read, written or deleted")

	require.NoError(t, os.MkdirAll(filepath.Join(root, "my show"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "my show", "ep 1.m4a"), []byte("audio"), 0644))
	written, err := stor.Create(testCtx, "my show/ep 2.m4a", bytes.NewBufferString("audio2"))
	require.NoError(t, err)
	assert.EqualValues(t, 6, written)
	file, err := stor.Open("my show/ep 1.m4a")
	require.NoError(t, err)
	require.NoError(t, file.Close())
	assert.NoError(t, stor.Delete(testCtx, "my show/ep 2.m4a"))
}
