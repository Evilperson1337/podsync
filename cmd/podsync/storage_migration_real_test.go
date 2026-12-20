package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Opt in with PODSYNC_S3_TEST_ENDPOINT against a disposable S3-compatible server using the test
// credentials below. This exercises the production CLI, uploader, copy, streaming read and switch.
func TestRealS3StorageMigrationVerifiesThenSwitchesAndKeepsSource(t *testing.T) {
	endpoint := os.Getenv("PODSYNC_S3_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("set PODSYNC_S3_TEST_ENDPOINT for real S3 migration")
	}
	t.Setenv("AWS_ACCESS_KEY_ID", "podsync-test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "podsync-test-secret")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "true")
	sess, err := session.NewSession(aws.NewConfig().WithEndpoint(endpoint).WithRegion("us-east-1").WithS3ForcePathStyle(true).WithCredentials(credentials.NewStaticCredentials("podsync-test", "podsync-test-secret", "")))
	require.NoError(t, err)
	api := s3.New(sess)
	bucket := fmt.Sprintf("podsync-migration-%d", time.Now().UnixNano())
	_, err = api.CreateBucket(&s3.CreateBucketInput{Bucket: &bucket})
	require.NoError(t, err)
	t.Cleanup(func() {
		list, _ := api.ListObjectsV2(&s3.ListObjectsV2Input{Bucket: &bucket})
		if list != nil {
			for _, item := range list.Contents {
				_, _ = api.DeleteObject(&s3.DeleteObjectInput{Bucket: &bucket, Key: item.Key})
			}
		}
		_, _ = api.DeleteBucket(&s3.DeleteBucketInput{Bucket: &bucket})
	})
	path, target := migrationConfigs(t, ".toml")
	config, err := LoadConfig(path)
	require.NoError(t, err)
	source, err := fs.NewLocal(config.Storage.Local.DataDir, false)
	require.NoError(t, err)
	for name, body := range map[string]string{"show.xml": "<rss>migration</rss>", "show/episode space.mp3": "synthetic audio", "empty": ""} {
		_, err := source.Create(t.Context(), name, strings.NewReader(body))
		require.NoError(t, err)
	}
	manifest, err := archive.Inventory(t.Context(), source, nil)
	require.NoError(t, err)
	targetText := fmt.Sprintf("[server]\nhostname='https://pods.example.test'\n[storage]\ntype='s3'\n[storage.s3]\nbucket=%q\nregion='us-east-1'\nendpoint_url=%q\nserve='podsync'\nforce_path_style=true\n", bucket, endpoint)
	require.NoError(t, os.WriteFile(target, []byte(targetText), 0600))
	var out bytes.Buffer
	require.Equal(t, 0, runStorageMigration(t.Context(), path, target, false, &out), out.String())
	listed, err := api.ListObjectsV2(&s3.ListObjectsV2Input{Bucket: &bucket})
	require.NoError(t, err)
	assert.Empty(t, listed.Contents, "preview uploads nothing")
	_, err = api.PutObject(&s3.PutObjectInput{Bucket: &bucket, Key: aws.String("show.xml"), Body: strings.NewReader("unrelated publication")})
	require.NoError(t, err)
	out.Reset()
	require.Equal(t, 1, runStorageMigration(t.Context(), path, target, true, &out), "a collision must prevent the configuration switch")
	unchanged, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, "local", unchanged.Storage.Type)
	_, err = api.DeleteObject(&s3.DeleteObjectInput{Bucket: &bucket, Key: aws.String("show.xml")})
	require.NoError(t, err)
	out.Reset()
	require.Equal(t, 0, runStorageMigration(t.Context(), path, target, true, &out), out.String())
	switched, err := LoadConfig(path)
	require.NoError(t, err)
	assert.Equal(t, "s3", switched.Storage.Type)
	destination, err := fs.NewS3(switched.Storage.S3)
	require.NoError(t, err)
	inventory, err := archive.Inventory(t.Context(), destination, nil)
	require.NoError(t, err)
	assert.Len(t, inventory, len(manifest))
	for _, object := range manifest {
		checksum, size, err := archive.Checksum(t.Context(), destination, object.Name)
		require.NoError(t, err)
		assert.Equal(t, object.SHA256, checksum)
		assert.Equal(t, object.Size, size)
		_, err = os.Stat(filepath.Join(source.RootDir(), object.Name))
		require.NoError(t, err)
	}
}
