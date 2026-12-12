package fs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublisherPublish(t *testing.T) {
	storage, err := NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	publisher := NewPublisher(storage)

	result, err := publisher.Publish(context.Background(), "feed/item.mp3", bytes.NewBufferString("hello"), PublishOptions{MinSize: 1})
	require.NoError(t, err)
	assert.EqualValues(t, 5, result.Size)
	data, err := os.ReadFile(filepath.Join(storage.RootDir(), "feed", "item.mp3"))
	require.NoError(t, err)
	assert.Equal(t, "hello", string(data))
}

// TestPublisherPublishRejectsTooSmall confirms that content shorter than MinSize is rejected before
// it becomes visible under the target name, not merely that Publish returns an error.
func TestPublisherPublishRejectsTooSmall(t *testing.T) {
	storage, err := NewLocal(t.TempDir(), false)
	require.NoError(t, err)
	publisher := NewPublisher(storage)

	_, err = publisher.Publish(context.Background(), "feed/item.mp3", bytes.NewBufferString("hi"), PublishOptions{MinSize: 3})
	require.Error(t, err)

	_, err = os.Stat(filepath.Join(storage.RootDir(), "feed", "item.mp3"))
	assert.True(t, os.IsNotExist(err), "rejected content must not be published")
}

func TestPublisherPublishNilStorage(t *testing.T) {
	var publisher *Publisher
	_, err := publisher.Publish(context.Background(), "name", bytes.NewBufferString("x"), PublishOptions{})
	assert.Error(t, err)

	publisher = &Publisher{}
	_, err = publisher.Publish(context.Background(), "name", bytes.NewBufferString("x"), PublishOptions{})
	assert.Error(t, err)
}
