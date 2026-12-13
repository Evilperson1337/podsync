package fs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3iface"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"
	"github.com/gabriel-vasile/mimetype"
	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
)

// S3Config is the configuration for a S3-compatible storage provider
type S3Config struct {
	// S3 Bucket to store files
	Bucket string `toml:"bucket" doc:"Bucket name."`
	// Region of the S3 service
	Region string `toml:"region" doc:"Bucket region, e.g. \"us-east-1\"."`
	// EndpointURL is an HTTP endpoint of the S3 API
	EndpointURL string `toml:"endpoint_url" doc:"S3 API endpoint, e.g. \"https://s3.us-west-2.amazonaws.com\"."`
	// Prefix is a prefix (subfolder) to use to build key names
	Prefix string `toml:"prefix" doc:"Optional key prefix inside the bucket. You may need to add it to server.hostname too."`
	// Serve is who serves the bucket's files to podcast apps.
	Serve          string `toml:"serve" enum:"bucket,podsync" doc:"Who serves feeds and episodes: \"bucket\" (default), where server.hostname points at a public bucket or CDN, or \"podsync\", where Podsync serves feeds and redirects episode downloads to short-lived signed URLs, so the bucket can stay private."`
	ForcePathStyle bool   `toml:"force_path_style" doc:"Use endpoint/bucket/key addressing instead of bucket.endpoint/key. Enable for S3-compatible endpoints that require path-style URLs."`
}

const (
	// S3ServeBucket: podcast apps fetch from the bucket or a CDN in front of it. The bucket is public.
	S3ServeBucket = "bucket"
	// S3ServePodsync: podcast apps fetch from Podsync, which reads feeds from the bucket and
	// redirects episode downloads to signed URLs. The bucket can be private.
	S3ServePodsync = "podsync"

	// presignExpiry is how long a signed episode URL works. An app that resumes a download after it
	// expires asks Podsync again and gets a fresh one.
	presignExpiry = time.Hour
	// maxProxiedSize caps a feed or OPML file Podsync reads from the bucket to serve itself.
	maxProxiedSize = 64 << 20
)

// S3 implements file storage for S3-compatible providers.
type S3 struct {
	api      s3iface.S3API
	uploader *s3manager.Uploader
	bucket   string
	prefix   string
	serve    string
}

// NewS3 creates an S3 storage backend from c. Credentials are resolved by the AWS SDK's default
// chain (AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY environment variables, shared config, etc.), not
// from S3Config.
func NewS3(c S3Config) (*S3, error) {
	cfg := aws.NewConfig().
		WithEndpoint(c.EndpointURL).
		WithRegion(c.Region).
		WithS3ForcePathStyle(c.ForcePathStyle).
		WithLogger(s3logger{}).
		WithLogLevel(aws.LogDebug)
	sess, err := session.NewSessionWithOptions(session.Options{Config: *cfg})
	if err != nil {
		return nil, errors.Wrap(err, "failed to initialize S3 session")
	}
	return &S3{
		api:      s3.New(sess),
		uploader: s3manager.NewUploader(sess),
		bucket:   c.Bucket,
		prefix:   c.Prefix,
		serve:    c.Serve,
	}, nil
}

// ServedByPodsync reports whether Podsync serves this bucket's files to podcast apps.
func (s *S3) ServedByPodsync() bool { return s.serve == S3ServePodsync }

// proxied reports whether Podsync reads a file from the bucket and serves it itself, rather than
// redirecting to it. Feeds and OPML are small and fetched often; episodes are large.
func proxied(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".xml", ".opml":
		return true
	}
	return false
}

// objectName turns a request path into a storage name: "/news.xml" becomes "news.xml".
func objectName(name string) string {
	return strings.TrimPrefix(path.Clean("/"+name), "/")
}

// Open serves feeds and OPML from the bucket when Podsync serves this bucket; episodes are
// redirected instead (see RedirectURL). In "bucket" mode the bucket is served by itself, so Podsync
// serves nothing from it.
func (s *S3) Open(name string) (http.File, error) {
	name = objectName(name)
	if !s.ServedByPodsync() || name == "" || !proxied(name) {
		return nil, os.ErrNotExist
	}
	key := s.buildKey(name)
	out, err := s.api.GetObject(&s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	if err != nil {
		if awsErr, ok := err.(awserr.Error); ok && (awsErr.Code() == s3.ErrCodeNoSuchKey || awsErr.Code() == "NotFound") {
			return nil, os.ErrNotExist
		}
		return nil, errors.Wrapf(err, "read %s from the bucket", key)
	}
	defer out.Body.Close()
	data, err := io.ReadAll(io.LimitReader(out.Body, maxProxiedSize+1))
	if err != nil {
		return nil, errors.Wrapf(err, "read %s from the bucket", key)
	}
	if len(data) > maxProxiedSize {
		return nil, errors.Errorf("%s is larger than %d bytes", key, maxProxiedSize)
	}
	modified := time.Time{}
	if out.LastModified != nil {
		modified = *out.LastModified
	}
	return &memFile{Reader: bytes.NewReader(data), info: memInfo{name: path.Base(name), size: int64(len(data)), modified: modified}}, nil
}

// RedirectURL returns a signed URL for an episode when Podsync serves this bucket, so the app
// downloads it from the bucket directly. The URL works for an hour. ok is false for files Podsync
// serves itself, and in "bucket" mode.
func (s *S3) RedirectURL(name string) (string, bool, error) {
	name = objectName(name)
	if !s.ServedByPodsync() || name == "" || proxied(name) {
		return "", false, nil
	}
	signed, err := s.signedURL(s.buildKey(name), presignExpiry)
	if err != nil {
		return "", false, err
	}
	return signed, true, nil
}

// signedURL signs a GET for key that works for expiry.
func (s *S3) signedURL(key string, expiry time.Duration) (string, error) {
	req, _ := s.api.GetObjectRequest(&s3.GetObjectInput{Bucket: &s.bucket, Key: &key})
	signed, err := req.Presign(expiry)
	return signed, errors.Wrapf(err, "sign a download URL for %s", key)
}

// ProbePublic checks whether the bucket answers anonymous requests. It finds one object with a
// signed listing, then asks for it without credentials. An empty bucket has nothing to probe, so
// checked is false. Providers report bucket policies differently; an anonymous request works the
// same on all of them.
func (s *S3) ProbePublic(ctx context.Context) (public bool, checked bool, err error) {
	list, err := s.api.ListObjectsV2WithContext(ctx, &s3.ListObjectsV2Input{Bucket: &s.bucket, Prefix: aws.String(s.prefix), MaxKeys: aws.Int64(1)})
	if err != nil {
		return false, false, errors.Wrap(err, "list the bucket")
	}
	if len(list.Contents) == 0 || list.Contents[0].Key == nil {
		return false, false, nil
	}
	req, _ := s.api.HeadObjectRequest(&s3.HeadObjectInput{Bucket: &s.bucket, Key: list.Contents[0].Key})
	req.Config.Credentials = credentials.AnonymousCredentials
	req.SetContext(ctx)
	err = req.Send()
	if err == nil {
		return true, true, nil
	}
	if req.HTTPResponse != nil && (req.HTTPResponse.StatusCode == http.StatusForbidden || req.HTTPResponse.StatusCode == http.StatusUnauthorized) {
		return false, true, nil
	}
	return false, false, errors.Wrap(err, "probe the bucket anonymously")
}

// memFile is a file read fully into memory, served by http.FileServer.
type memFile struct {
	*bytes.Reader
	info memInfo
}

func (f *memFile) Close() error                       { return nil }
func (f *memFile) Readdir(int) ([]os.FileInfo, error) { return nil, os.ErrInvalid }
func (f *memFile) Stat() (os.FileInfo, error)         { return f.info, nil }

type memInfo struct {
	name     string
	size     int64
	modified time.Time
}

func (i memInfo) Name() string       { return i.name }
func (i memInfo) Size() int64        { return i.size }
func (i memInfo) Mode() os.FileMode  { return 0o444 }
func (i memInfo) ModTime() time.Time { return i.modified }
func (i memInfo) IsDir() bool        { return false }
func (i memInfo) Sys() interface{}   { return nil }

// Delete removes name from the bucket, mapping a "not found" response to os.ErrNotExist so callers
// can use os.IsNotExist regardless of backend.
func (s *S3) Delete(ctx context.Context, name string) error {
	key := s.buildKey(name)
	_, err := s.api.DeleteObjectWithContext(ctx, &s3.DeleteObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	})
	if err != nil {
		if awsErr, ok := err.(awserr.Error); ok {
			if awsErr.Code() == "NotFound" {
				return os.ErrNotExist
			}
		}
	}
	return err
}

// Create uploads reader's content to name via a staged publish session, so a reader can never
// observe a partially uploaded object at name.
func (s *S3) Create(ctx context.Context, name string, reader io.Reader) (int64, error) {
	session, err := s.BeginPublish(ctx, name)
	if err != nil {
		return 0, err
	}
	defer session.Abort()
	if _, err := io.Copy(session, reader); err != nil {
		return 0, errors.Wrap(err, "failed to stage file")
	}
	return session.Commit(ctx)
}

// BeginPublish stages content to a local temporary file first, since S3 uploads need to know the
// content length and MIME type up front; the upload itself happens in Commit.
func (s *S3) BeginPublish(_ctx context.Context, name string) (PublishSession, error) {
	tmp, err := os.CreateTemp("", "podsync-s3-publish-*")
	if err != nil {
		return nil, errors.Wrap(err, "failed to create publish staging file")
	}
	return &s3PublishSession{storage: s, file: tmp, name: name, tmpPath: tmp.Name()}, nil
}

// Size returns the size in bytes of the object stored at name, mapping a "not found" response to
// os.ErrNotExist so callers can use os.IsNotExist regardless of backend.
func (s *S3) Size(ctx context.Context, name string) (int64, error) {
	key := s.buildKey(name)
	logger := log.WithField("key", key)

	logger.Debugf("getting file size from %s", s.bucket)
	resp, err := s.api.HeadObjectWithContext(ctx, &s3.HeadObjectInput{
		Bucket: &s.bucket,
		Key:    &key,
	})
	if err != nil {
		if awsErr, ok := err.(awserr.Error); ok {
			if awsErr.Code() == "NotFound" {
				return 0, os.ErrNotExist
			}
		}
		return 0, errors.Wrap(err, "failed to get file size")
	}

	return *resp.ContentLength, nil
}

// buildKey maps a storage name to its final bucket key, under the configured prefix.
func (s *S3) buildKey(name string) string {
	return path.Join(s.prefix, name)
}

// tempKey returns a unique staging key for name's upload, distinct from its final key so the
// object at buildKey(name) is only ever created or replaced by the atomic copy in Commit.
func (s *S3) tempKey(name string) string {
	return fmt.Sprintf("%s.tmp-%d", s.buildKey(name), time.Now().UTC().UnixNano())
}

type s3PublishSession struct {
	storage *S3
	file    *os.File
	name    string
	tmpPath string
	closed  bool
}

func (s *s3PublishSession) Write(p []byte) (int, error) { return s.file.Write(p) }

func (s *s3PublishSession) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	return s.file.Close()
}

// Commit uploads the staged local file to a temporary key, then publishes it by copying that
// object onto its final key (an atomic operation in S3), and finally removes the temporary object.
// Uploading to a temporary key first, rather than uploading directly to the final key, means a
// reader can never observe a partially uploaded object under the final name. The temporary object
// is best-effort cleaned up on both the success and failure paths; a leftover ".tmp-<timestamp>"
// object indicates a delete that didn't get through, not a stuck or ongoing publish.
func (s *s3PublishSession) Commit(ctx context.Context) (int64, error) {
	if err := s.Close(); err != nil {
		return 0, err
	}
	file, err := os.Open(s.tmpPath)
	if err != nil {
		return 0, errors.Wrap(err, "failed to open staged publish file")
	}
	defer file.Close()

	key := s.storage.buildKey(s.name)
	tempKey := s.storage.tempKey(s.name)
	logger := log.WithFields(log.Fields{"key": key, "temp_key": tempKey})

	buf := make([]byte, 512)
	n, err := io.ReadFull(file, buf)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return 0, errors.Wrap(err, "failed to read file header for MIME detection")
	}
	head := buf[:n]
	m := mimetype.Detect(head)
	body := io.MultiReader(bytes.NewReader(head), file)
	info, err := os.Stat(s.tmpPath)
	if err != nil {
		return 0, errors.Wrap(err, "failed to stat staged publish file")
	}

	logger.Infof("uploading staged file to %s", s.storage.bucket)
	_, err = s.storage.uploader.UploadWithContext(ctx, &s3manager.UploadInput{
		Body:        body,
		Bucket:      &s.storage.bucket,
		ContentType: aws.String(m.String()),
		Key:         &tempKey,
	})
	if err != nil {
		return 0, errors.Wrap(err, "failed to upload file")
	}
	_, err = s.storage.api.CopyObjectWithContext(ctx, &s3.CopyObjectInput{
		Bucket:      &s.storage.bucket,
		CopySource:  aws.String(path.Join(s.storage.bucket, tempKey)),
		ContentType: aws.String(m.String()),
		Key:         &key,
	})
	if err != nil {
		_, _ = s.storage.api.DeleteObjectWithContext(ctx, &s3.DeleteObjectInput{Bucket: &s.storage.bucket, Key: &tempKey})
		return 0, errors.Wrap(err, "failed to publish staged file")
	}
	_, _ = s.storage.api.DeleteObjectWithContext(ctx, &s3.DeleteObjectInput{Bucket: &s.storage.bucket, Key: &tempKey})
	return info.Size(), nil
}

// Abort discards the local staging file. It is a safe no-op after a successful Commit, which has
// already removed tmpPath; os.Remove's "not exist" error is swallowed in that case.
func (s *s3PublishSession) Abort() error {
	_ = s.Close()
	if err := os.Remove(s.tmpPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// s3logger adapts the AWS SDK's request/response tracing (enabled via aws.LogDebug in NewS3) to
// logrus, so it only appears in Podsync's own logs at debug level instead of on stderr.
type s3logger struct{}

func (s s3logger) Log(args ...interface{}) {
	log.Debug(args...)
}
