package main

import (
	"context"
	"time"

	log "github.com/sirupsen/logrus"
)

// publicProbe is what warnIfBucketIsPublic needs from S3 storage.
type publicProbe interface {
	ProbePublic(ctx context.Context) (public bool, checked bool, err error)
}

// warnIfBucketIsPublic checks, once at startup, whether a bucket Podsync serves also answers
// anonymous requests. In "podsync" mode the bucket should be private: anyone could otherwise skip
// Podsync and read it directly. The check runs in the background, so a slow bucket does not hold
// up startup, and it never stops Podsync.
func warnIfBucketIsPublic(ctx context.Context, bucket publicProbe) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	public, checked, err := bucket.ProbePublic(ctx)
	switch {
	case err != nil:
		log.WithError(err).Warn("could not check whether the S3 bucket is public")
	case !checked:
		log.Debug("the S3 bucket is empty, so whether it is public was not checked")
	case public:
		log.Warn(`the S3 bucket answers anonymous requests. With storage.s3.serve = "podsync" it should be private: ` +
			"anyone can read it directly, without going through Podsync. Make the bucket private, or switch serve back to \"bucket\".")
	default:
		log.Info("the S3 bucket refuses anonymous requests, as it should when Podsync serves it")
	}
}
