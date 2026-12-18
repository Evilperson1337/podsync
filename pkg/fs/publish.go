package fs

import (
	"context"
	"fmt"
	"io"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"
)

// PublishOptions controls validation performed by Publisher.Publish.
type PublishOptions struct {
	// MinSize rejects a publish whose staged or committed content is smaller than this many bytes.
	// Zero (the default) disables the check. This guards against publishing a truncated or empty
	// file, e.g. from a download or render step that failed partway through but returned no error.
	MinSize int64
}

// PublishResult reports the outcome of a successful Publish.
type PublishResult struct {
	// Size is the number of bytes written to the backend.
	Size int64
}

// Publisher wraps a Storage backend with a stage/validate/commit publish flow, so partially
// written or too-small content is never made visible under its final name. Prefer Publisher over
// calling Storage.BeginPublish directly.
type Publisher struct {
	storage Storage
}

// NewPublisher wraps storage in a Publisher.
func NewPublisher(storage Storage) *Publisher {
	return &Publisher{storage: storage}
}

// Publish stages reader's content into storage under name, checks it against opts, and commits it.
// If the staged content is smaller than opts.MinSize, Publish returns an error before committing,
// so nothing becomes visible under name. Note that the equivalent check after Commit exists only as
// a safety net for a future backend whose committed size could differ from what was staged; for the
// current Local and S3 backends the two sizes are always equal, so once Commit has succeeded the
// content is already visible under name and Abort can no longer prevent that.
func (p *Publisher) Publish(ctx context.Context, name string, reader io.Reader, opts PublishOptions) (*PublishResult, error) {
	if p == nil || p.storage == nil {
		return nil, fmt.Errorf("publisher storage is nil")
	}
	session, err := p.storage.BeginPublish(ctx, name)
	if err != nil {
		return nil, err
	}
	defer session.Abort()

	stagedBytes, err := io.Copy(session, reader)
	if err != nil {
		return nil, errors.Wrap(err, "failed to stage publish content")
	}
	if opts.MinSize > 0 && stagedBytes < opts.MinSize {
		return nil, fmt.Errorf("staged content smaller than required minimum: %d < %d", stagedBytes, opts.MinSize)
	}

	log.WithFields(log.Fields{"name": name, "staged_bytes": stagedBytes, "min_size": opts.MinSize}).Debug("publishing staged content")
	written, err := session.Commit(ctx)
	if err != nil {
		return nil, err
	}
	// By this point the content is already visible under name for both current backends: this check
	// cannot undo that, it only turns an unexpected size mismatch into a returned error instead of
	// silently publishing short content.
	if opts.MinSize > 0 && written < opts.MinSize {
		return nil, fmt.Errorf("published content smaller than required minimum: %d < %d", written, opts.MinSize)
	}
	return &PublishResult{Size: written}, nil
}
