package fs

// Tests against a real S3-compatible server, which, unlike the fake endpoint, checks signatures
// and bucket policies. They are skipped unless PODSYNC_S3_TEST_ENDPOINT is set. Any server that
// accepts the credentials below works; RustFS is one with a public image:
//
//	docker run -d --name podsync-s3-test -p 127.0.0.1:19000:9000 \
//	  -e RUSTFS_ACCESS_KEY=podsync-test -e RUSTFS_SECRET_KEY=podsync-test-secret rustfs/rustfs
//	PODSYNC_S3_TEST_ENDPOINT=http://127.0.0.1:19000 go test ./pkg/fs/ -run RealS3 -v

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func realS3Storage(t *testing.T) (*S3, *s3.S3) {
	t.Helper()
	endpoint := os.Getenv("PODSYNC_S3_TEST_ENDPOINT")
	if endpoint == "" {
		t.Skip("set PODSYNC_S3_TEST_ENDPOINT to run the real S3 tests")
	}
	sess, err := session.NewSession(aws.NewConfig().
		WithEndpoint(endpoint).
		WithRegion("us-east-1").
		WithS3ForcePathStyle(true).
		WithCredentials(credentials.NewStaticCredentials("podsync-test", "podsync-test-secret", "")))
	require.NoError(t, err)
	api := s3.New(sess)

	bucket := fmt.Sprintf("podsync-test-%d", time.Now().UnixNano())
	_, err = api.CreateBucket(&s3.CreateBucketInput{Bucket: aws.String(bucket)})
	require.NoError(t, err)
	t.Cleanup(func() {
		list, _ := api.ListObjectsV2(&s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
		if list != nil {
			for _, o := range list.Contents {
				_, _ = api.DeleteObject(&s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: o.Key})
			}
		}
		_, _ = api.DeleteBucket(&s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})
	for key, body := range map[string]string{"shows/news.xml": "<rss>news</rss>", "shows/news/ep1.mp3": "synthetic audio"} {
		_, err := api.PutObject(&s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(body)})
		require.NoError(t, err)
	}
	return &S3{api: api, bucket: bucket, prefix: "shows", serve: S3ServePodsync}, api
}

func TestRealS3SignedEpisodeURLIsCheckedByTheServer(t *testing.T) {
	s, _ := realS3Storage(t)

	target, ok, err := s.RedirectURL("/news/ep1.mp3")
	require.NoError(t, err)
	require.True(t, ok)
	resp, err := http.Get(target)
	require.NoError(t, err)
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, string(body))
	assert.Equal(t, "synthetic audio", string(body), "the server accepted the signature")

	// A tampered signature is refused, so the signature really is checked.
	u, err := url.Parse(target)
	require.NoError(t, err)
	q := u.Query()
	q.Set("X-Amz-Signature", strings.Repeat("0", len(q.Get("X-Amz-Signature"))))
	u.RawQuery = q.Encode()
	tampered, err := http.Get(u.String())
	require.NoError(t, err)
	_ = tampered.Body.Close()
	assert.Equal(t, http.StatusForbidden, tampered.StatusCode)

	// The private bucket refuses the object without a signature.
	u.RawQuery = ""
	plain, err := http.Get(u.String())
	require.NoError(t, err)
	_ = plain.Body.Close()
	assert.Equal(t, http.StatusForbidden, plain.StatusCode)
}

func TestRealS3ServesFeedsThroughPodsync(t *testing.T) {
	s, _ := realS3Storage(t)
	f, err := s.Open("/news.xml")
	require.NoError(t, err)
	data, err := io.ReadAll(f)
	require.NoError(t, err)
	assert.Equal(t, "<rss>news</rss>", string(data))
}

func TestRealS3ProbeTellsPrivateFromPublic(t *testing.T) {
	s, api := realS3Storage(t)
	ctx := context.Background()

	public, checked, err := s.ProbePublic(ctx)
	require.NoError(t, err)
	require.True(t, checked)
	assert.False(t, public, "a new bucket is private")

	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::%s/*"]}]}`, s.bucket)
	_, err = api.PutBucketPolicy(&s3.PutBucketPolicyInput{Bucket: aws.String(s.bucket), Policy: aws.String(policy)})
	require.NoError(t, err)

	public, checked, err = s.ProbePublic(ctx)
	require.NoError(t, err)
	require.True(t, checked)
	assert.True(t, public, "after a public-read policy, the anonymous probe succeeds")
}

// The URL stops working once its expiry passes. One hour is too long to wait in a test, so this
// signs the same way with a one-second expiry.
func TestRealS3SignedURLStopsWorkingAfterItsExpiry(t *testing.T) {
	s, _ := realS3Storage(t)
	target, err := s.signedURL(s.buildKey("news/ep1.mp3"), time.Second)
	require.NoError(t, err)

	resp, err := http.Get(target)
	require.NoError(t, err)
	_ = resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode, "the URL works before it expires")

	time.Sleep(2500 * time.Millisecond)
	expired, err := http.Get(target)
	require.NoError(t, err)
	_ = expired.Body.Close()
	assert.Equal(t, http.StatusForbidden, expired.StatusCode, "the same URL is refused after it expires")
}
