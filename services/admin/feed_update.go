package admin

import (
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/services/update"
)

// FollowFeedUpdate follows an update of a feed as a feed-update operation. "Update now" and the
// schedule both start updates through it, so they share one operation per feed: while an update of
// the feed is followed, it returns that operation and does not call enqueue. Otherwise it starts an
// operation owned by owner and calls enqueue with the watcher that moves it. Queued is what enqueue
// reports. When enqueue fails, the operation is discarded and the error returned.
func FollowFeedUpdate(ops *operation.Registry, feedID, owner string, enqueue func(update.RunWatcher) (bool, error)) (op operation.Operation, queued bool, err error) {
	op, started := ops.Join("feed-update:"+feedID, operation.Spec{Kind: operation.KindFeedUpdate, Label: "Update " + feedID, FeedID: feedID, Owner: owner})
	if !started {
		return op, false, nil
	}
	queued, err = enqueue(operationWatcher{ops: ops, id: op.ID})
	if err != nil {
		ops.Discard(op.ID)
		return operation.Operation{}, false, err
	}
	return op, queued, nil
}

// updateFailed is what a failed feed update operation says. The error itself is logged.
const updateFailed = "The update failed. The Podsync log has the details."

// operationWatcher moves an operation as the feed update it follows starts and ends.
type operationWatcher struct {
	ops *operation.Registry
	id  string
}

func (o operationWatcher) RunStarted() {
	logTransition(o.id, o.ops.Running(o.id))
}

func (o operationWatcher) RunFinished(err error) {
	switch {
	case errors.Is(err, update.ErrStopping):
		logTransition(o.id, o.ops.Fail(o.id, err.Error()))
		return
	case err != nil:
		// An update error can quote request URLs with API keys in them, so it stays in the log.
		logTransition(o.id, o.ops.Fail(o.id, updateFailed))
		return
	}
	logTransition(o.id, o.ops.Succeed(o.id))
}
