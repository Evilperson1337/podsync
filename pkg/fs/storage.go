package fs

import (
	"context"
	"io"
	"net/http"
)

// PublishSession is a single staged write to a Storage backend, opened by Storage.BeginPublish.
// Content written to the session is not visible to readers of the target name until Commit
// succeeds. Callers must call exactly one of Commit or Abort, and should typically defer Abort
// immediately after opening the session: calling Abort after a successful Commit must be a safe
// no-op for every implementation.
type PublishSession interface {
	io.WriteCloser
	// Commit finalizes the staged content, making it visible under the name it was opened for, and
	// returns the number of bytes written.
	Commit(ctx context.Context) (int64, error)
	// Abort discards the staged content. It is a no-op if Commit already succeeded.
	Abort() error
}

// Storage is a file system interface to host downloaded episodes and feeds.
type Storage interface {
	// FileSystem must be implemented to in order to pass Storage interface to HTTP file server.
	http.FileSystem

	// Create will create a new file from reader
	Create(ctx context.Context, name string, reader io.Reader) (int64, error)

	// BeginPublish opens an explicit staged publish session.
	BeginPublish(ctx context.Context, name string) (PublishSession, error)

	// Delete deletes the file
	Delete(ctx context.Context, name string) error

	// Size returns a storage object's size in bytes
	Size(ctx context.Context, name string) (int64, error)
}

// Config is a configuration for the file storage backend
type Config struct {
	// Type is the type of file system to use
	Type  string      `toml:"type" enum:"local,s3" doc:"Storage backend: \"local\" (default) or \"s3\"."`
	Local LocalConfig `toml:"local" doc:"Local disk storage settings."`
	S3    S3Config    `toml:"s3" doc:"S3-compatible storage settings. Credentials come from AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY."`
}
