// Package webhook delivers typed signals with durable, bounded retries.
package webhook

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/netpolicy"
	"github.com/mxpv/podsync/pkg/restoregate"
	log "github.com/sirupsen/logrus"
)

type Store interface {
	PrepareWebhookDeliveries(context.Context) error
	ClaimDueWebhook(context.Context) (mgmtstore.WebhookDelivery, mgmtstore.WebhookAttempt, bool, error)
	FinishWebhookAttempt(context.Context, mgmtstore.WebhookAttempt, bool, int, string) error
	PruneWebhookAttempts(context.Context) error
}

type Sender interface {
	PostWebhook(context.Context, string, string, []byte) (int, error)
}

type Worker struct {
	Store  Store
	Sender Sender
	// Gate, when set, pauses delivery passes while a restore window is active. A delivery already
	// in an HTTP request finishes; no new claim starts.
	Gate *restoregate.Gate
}

func (w Worker) paused() bool { return w.Gate != nil && w.Gate.Active() }

// ResolveURL never returns a literal URL from the database. Operators put the actual URL in an
// environment variable or a file outside the management store.
func ResolveURL(ref string) (string, error) {
	if strings.HasPrefix(ref, "env:") && len(ref) > 4 {
		value := os.Getenv(strings.TrimPrefix(ref, "env:"))
		if value == "" {
			return "", errors.New("webhook URL reference is empty")
		}
		return strings.TrimSpace(value), nil
	}
	if strings.HasPrefix(ref, "file:") && len(ref) > 5 {
		file, err := os.Open(strings.TrimPrefix(ref, "file:"))
		if err != nil {
			return "", errors.New("webhook URL file cannot be read")
		}
		defer file.Close()
		value, err := io.ReadAll(io.LimitReader(file, 4097))
		if err != nil {
			return "", errors.New("webhook URL file cannot be read")
		}
		if len(value) > 4096 || strings.TrimSpace(string(value)) == "" {
			return "", errors.New("webhook URL file is invalid")
		}
		return strings.TrimSpace(string(value)), nil
	}
	return "", errors.New("invalid webhook URL reference")
}

// RunOnce prepares pending outbox pointers, then sends each due delivery. The claim is durable
// before POST, so a crash after receiver acceptance leaves an uncertain attempt to retry.
func (w Worker) RunOnce(ctx context.Context) error {
	if w.paused() {
		return nil
	}
	if err := w.Store.PrepareWebhookDeliveries(ctx); err != nil {
		return err
	}
	for {
		if w.paused() {
			return nil
		}
		delivery, attempt, ok, err := w.Store.ClaimDueWebhook(ctx)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if w.paused() {
			// The durable claim expires its lease and is retried with the same event ID after the
			// restore; nothing is sent while the restore gate is held.
			return nil
		}
		url, err := ResolveURL(delivery.URLRef)
		code, status, success := "", 0, false
		if err != nil {
			code = "invalid_reference"
		} else {
			payload, marshalErr := json.Marshal(delivery.Event)
			if marshalErr != nil {
				return marshalErr
			}
			status, err = w.Sender.PostWebhook(ctx, url, delivery.Event.ID, payload)
			success = err == nil && status >= 200 && status < 300
			switch {
			case errors.Is(err, netpolicy.ErrDenied):
				code = "destination_denied"
			case err != nil:
				code = "network_error"
			case !success:
				code = "http_error"
			}
		}
		// A cancelled process leaves the claim open for restart rather than falsely recording a
		// confirmed failure. A finished request gets a short fresh context to record its outcome.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		finishCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err = w.Store.FinishWebhookAttempt(finishCtx, attempt, success, status, code)
		cancel()
		if err != nil {
			return err
		}
	}
}

func (w Worker) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	prune := time.NewTicker(24 * time.Hour)
	defer prune.Stop()
	for {
		if !w.paused() {
			if err := w.RunOnce(ctx); err != nil && ctx.Err() == nil {
				log.WithError(err).Error("webhook delivery pass failed")
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-prune.C:
			if w.paused() {
				continue
			}
			if err := w.Store.PruneWebhookAttempts(ctx); err != nil && ctx.Err() == nil {
				log.WithError(err).Error("webhook attempt retention failed")
			}
		}
	}
}
