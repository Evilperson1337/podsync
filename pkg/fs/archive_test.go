package fs

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalArchiveListsRegularObjectsAndRefusesEscapes(t *testing.T) {
	storage, _ := NewLocal(t.TempDir(), false)
	_, err := storage.Create(t.Context(), "feed/episode.mp3", strings.NewReader("media"))
	require.NoError(t, err)
	items, err := storage.ListObjects(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "feed/episode.mp3", items[0].Name)
	for _, name := range []string{"..", "../secret", "/etc/passwd", "feed/../secret", "feed\\secret"} {
		_, err := storage.OpenObject(t.Context(), name)
		require.Error(t, err, name)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(storage.RootDir(), "outside")); err == nil {
		_, err := storage.ListObjects(context.Background())
		require.ErrorContains(t, err, "symbolic link")
		_, err = storage.OpenObject(t.Context(), "outside/secret")
		require.Error(t, err, "rooted reads cannot follow a symlink out of storage")
	}
}

func (m *mockS3API) ListObjectsV2PagesWithContext(_ aws.Context, input *s3.ListObjectsV2Input, fn func(*s3.ListObjectsV2Output, bool) bool, _ ...request.Option) error {
	page := &s3.ListObjectsV2Output{}
	for name, body := range m.files {
		if strings.HasPrefix(name, aws.StringValue(input.Prefix)) {
			name := name
			page.Contents = append(page.Contents, &s3.Object{Key: &name, Size: aws.Int64(int64(len(body)))})
		}
	}
	fn(page, true)
	return nil
}
func (m *mockS3API) GetObjectWithContext(_ aws.Context, input *s3.GetObjectInput, _ ...request.Option) (*s3.GetObjectOutput, error) {
	body, ok := m.files[*input.Key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(string(body)))}, nil
}

func TestS3ArchiveStreamsMediaEvenWhenPublicOpenRedirects(t *testing.T) {
	storage, err := newMockS3(map[string][]byte{"shows/feed/episode.mp3": []byte("media"), "other/outside.mp3": []byte("outside")}, "shows")
	require.NoError(t, err)
	storage.serve = S3ServePodsync
	items, err := storage.ListObjects(t.Context())
	require.NoError(t, err)
	require.Len(t, items, 1)
	assert.Equal(t, "feed/episode.mp3", items[0].Name)
	reader, err := storage.OpenObject(t.Context(), items[0].Name)
	require.NoError(t, err)
	defer reader.Close()
	body, err := io.ReadAll(reader)
	require.NoError(t, err)
	assert.Equal(t, "media", string(body))
}

func TestS3ArchiveListsTheSamePrefixUsedForUploads(t *testing.T) {
	for _, prefix := range []string{"", "shows", "/shows/", "shows//nested/"} {
		storage, err := newMockS3(map[string][]byte{}, prefix)
		require.NoError(t, err)
		storage.api.(*mockS3API).files[storage.buildKey("feed/episode.mp3")] = []byte("media")
		items, err := storage.ListObjects(t.Context())
		require.NoError(t, err)
		require.Len(t, items, 1, prefix)
		assert.Equal(t, "feed/episode.mp3", items[0].Name)
	}
}
