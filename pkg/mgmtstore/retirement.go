package mgmtstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/mxpv/podsync/pkg/signal"
)

var ErrFeedAlreadyRetired = errors.New("feed is already retired")
var ErrFeedNotRetired = errors.New("feed is not retired")
var ErrFeedAlreadyPaused = errors.New("feed is already paused")
var ErrFeedNotPaused = errors.New("feed is not paused")
var ErrFeedAlreadyArchived = errors.New("feed is already archived")
var ErrFeedAlreadyUnpublished = errors.New("feed is already unpublished")
var ErrFeedNotUnpublished = errors.New("feed is not unpublished")
var ErrFeedNotActive = errors.New("feed updates are not active")

// FeedAction is one explicit, revision-checked lifecycle transition.
type FeedAction string

const (
	ActionPause     FeedAction = "pause"
	ActionResume    FeedAction = "resume"
	ActionArchive   FeedAction = "archive"
	ActionUnpublish FeedAction = "unpublish"
	ActionRepublish FeedAction = "republish"
	ActionRetire    FeedAction = "retire"
	ActionRestore   FeedAction = "restore"
)

var lifecycleActions = []FeedAction{
	ActionPause, ActionResume, ActionArchive, ActionUnpublish, ActionRepublish, ActionRetire, ActionRestore,
}

// FeedLifecycle is the durable update and publication state of one feed. The flags are
// independent: paused and archived stop scheduling (archive also freezes automatic retention
// cleanup), unpublished disables public RSS/OPML/enclosure access while keeping media and
// history, and retired keeps the configuration and published bytes (P7-4). Deleting starts
// permanent deletion of a retired feed and cannot be restored.
type FeedLifecycle struct {
	ID            string `json:"id"`
	Revision      int64  `json:"revision"`
	PausedAt      string `json:"paused_at,omitempty"`
	ArchivedAt    string `json:"archived_at,omitempty"`
	UnpublishedAt string `json:"unpublished_at,omitempty"`
	// SavedOPML is the publication preference captured when the feed is first unpublished or
	// restored, and reused on republish. Nil means no preference was captured yet.
	SavedOPML  *bool  `json:"saved_opml,omitempty"`
	RetiredAt  string `json:"retired_at,omitempty"`
	DeletingAt string `json:"deleting_at,omitempty"`
}

func (f FeedLifecycle) Paused() bool      { return f.PausedAt != "" }
func (f FeedLifecycle) Archived() bool    { return f.ArchivedAt != "" }
func (f FeedLifecycle) Unpublished() bool { return f.UnpublishedAt != "" }
func (f FeedLifecycle) Retired() bool     { return f.RetiredAt != "" }
func (f FeedLifecycle) Deleting() bool    { return f.DeletingAt != "" }

// Stopped reports whether new updates are blocked for this feed. Deletion implies retirement.
func (f FeedLifecycle) Stopped() bool {
	return f.Paused() || f.Archived() || f.Retired() || f.Deleting()
}

// OPMLIncluded reports whether the feed belongs in OPML for a given configured preference.
// Unpublished feeds are always excluded; otherwise a captured saved preference wins.
func (f FeedLifecycle) OPMLIncluded(configured bool) bool {
	if f.Unpublished() || f.Deleting() {
		return false
	}
	if f.SavedOPML != nil {
		return *f.SavedOPML
	}
	return configured
}

// CheckFeedAction validates whether action is available from state, ignoring revision.
func CheckFeedAction(state FeedLifecycle, action FeedAction) error {
	if state.Deleting() {
		return ErrFeedDeleting
	}
	switch action {
	case ActionPause:
		if state.Paused() {
			return ErrFeedAlreadyPaused
		}
		if state.Archived() || state.Retired() {
			return ErrFeedNotActive
		}
	case ActionResume:
		if state.Retired() {
			return ErrFeedNotActive
		}
		if !state.Paused() && !state.Archived() {
			return ErrFeedNotPaused
		}
	case ActionArchive:
		if state.Archived() {
			return ErrFeedAlreadyArchived
		}
		if state.Retired() {
			return ErrFeedNotActive
		}
	case ActionUnpublish:
		if state.Unpublished() {
			return ErrFeedAlreadyUnpublished
		}
	case ActionRepublish:
		if !state.Unpublished() {
			return ErrFeedNotUnpublished
		}
	case ActionRetire:
		if state.Retired() {
			return ErrFeedAlreadyRetired
		}
	case ActionRestore:
		if !state.Retired() {
			return ErrFeedNotRetired
		}
	default:
		return fmt.Errorf("unknown feed lifecycle action %q", action)
	}
	return nil
}

// AvailableFeedActions lists the actions currently valid for state, in a fixed order.
func AvailableFeedActions(state FeedLifecycle) []FeedAction {
	actions := make([]FeedAction, 0, len(lifecycleActions))
	for _, action := range lifecycleActions {
		if CheckFeedAction(state, action) == nil {
			actions = append(actions, action)
		}
	}
	return actions
}

func signalKindForAction(action FeedAction) (signal.Type, error) {
	switch action {
	case ActionPause:
		return signal.FeedPaused, nil
	case ActionResume:
		return signal.FeedResumed, nil
	case ActionArchive:
		return signal.FeedArchived, nil
	case ActionUnpublish:
		return signal.FeedUnpublished, nil
	case ActionRepublish:
		return signal.FeedRepublished, nil
	case ActionRetire:
		return signal.FeedRetired, nil
	case ActionRestore:
		return signal.FeedRestored, nil
	default:
		return "", fmt.Errorf("unknown feed lifecycle action %q", action)
	}
}

const lifecycleColumns = `id, revision, paused_at, archived_at, unpublished_at, saved_opml, retired_at, deleting_at`

type rowScanner interface{ Scan(...any) error }

func scanLifecycle(row rowScanner) (FeedLifecycle, error) {
	var (
		state FeedLifecycle
		saved sql.NullBool
	)
	err := row.Scan(&state.ID, &state.Revision, &state.PausedAt, &state.ArchivedAt, &state.UnpublishedAt, &saved, &state.RetiredAt, &state.DeletingAt)
	if saved.Valid {
		value := saved.Bool
		state.SavedOPML = &value
	}
	return state, err
}

func (s *Store) FeedLifecycle(ctx context.Context, id string) (FeedLifecycle, error) {
	return scanLifecycle(s.db().QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id))
}

func (s *Store) FeedLifecycles(ctx context.Context) ([]FeedLifecycle, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := make([]FeedLifecycle, 0)
	for rows.Next() {
		item, err := scanLifecycle(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Store) RetiredFeedIDs(ctx context.Context) (map[string]bool, error) {
	states, err := s.FeedLifecycles(ctx)
	if err != nil {
		return nil, err
	}
	retired := make(map[string]bool)
	for _, state := range states {
		if state.Retired() {
			retired[state.ID] = true
		}
	}
	return retired, nil
}

// StoppedFeedIDs lists feeds whose scheduling is stopped by pause, archive, retirement or
// deletion. The scheduler withholds all of them.
func (s *Store) StoppedFeedIDs(ctx context.Context) (map[string]bool, error) {
	states, err := s.FeedLifecycles(ctx)
	if err != nil {
		return nil, err
	}
	stopped := make(map[string]bool)
	for _, state := range states {
		if state.Stopped() {
			stopped[state.ID] = true
		}
	}
	return stopped, nil
}

// UnpublishedFeedIDs lists feeds whose public RSS, OPML entry and enclosures are disabled.
func (s *Store) UnpublishedFeedIDs(ctx context.Context) (map[string]bool, error) {
	states, err := s.FeedLifecycles(ctx)
	if err != nil {
		return nil, err
	}
	unpublished := make(map[string]bool)
	for _, state := range states {
		if state.Unpublished() || state.Deleting() {
			unpublished[state.ID] = true
		}
	}
	return unpublished, nil
}

// ApplyFeedAction commits one lifecycle transition using the feed's configured OPML preference
// for a newly saved preference. The running controller uses ApplyFeedActionWithPreference with
// its live configuration instead.
func (s *Store) ApplyFeedAction(ctx context.Context, id string, expected int64, action FeedAction) (FeedLifecycle, error) {
	return s.ApplyFeedActionWithPreference(ctx, id, expected, action, s.configuredOPMLPreference(ctx, id))
}

func (s *Store) configuredOPMLPreference(ctx context.Context, id string) bool {
	var settings string
	if err := s.db().QueryRowContext(ctx, `SELECT settings FROM feeds WHERE id = ?`, id).Scan(&settings); err != nil {
		return false
	}
	for _, line := range strings.Split(settings, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "opml" {
			return strings.TrimSpace(value) == "true"
		}
	}
	return false
}

// ApplyFeedActionWithPreference commits one lifecycle transition, its signal event and outbox
// pointer together. The expected revision prevents a stale plan from acting. opmlPreference is
// the configured preference saved on unpublish/restore when no preference was captured yet.
func (s *Store) ApplyFeedActionWithPreference(ctx context.Context, id string, expected int64, action FeedAction, opmlPreference bool) (FeedLifecycle, error) {
	kind, err := signalKindForAction(action)
	if err != nil {
		return FeedLifecycle{}, err
	}
	event, err := s.newSignal(kind, id, "")
	if err != nil {
		return FeedLifecycle{}, err
	}
	var state FeedLifecycle
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var err error
		if state, err = scanLifecycle(tx.QueryRowContext(ctx, `SELECT `+lifecycleColumns+` FROM feeds WHERE id = ?`, id)); err != nil {
			return err
		}
		if state.Revision != expected {
			return ErrRevisionConflict
		}
		if err := CheckFeedAction(state, action); err != nil {
			return err
		}
		now := event.OccurredAt
		next := state
		switch action {
		case ActionPause:
			next.PausedAt = now
		case ActionResume:
			next.PausedAt = ""
			next.ArchivedAt = ""
		case ActionArchive:
			next.ArchivedAt = now
		case ActionUnpublish:
			next.UnpublishedAt = now
			if next.SavedOPML == nil {
				value := opmlPreference
				next.SavedOPML = &value
			}
		case ActionRepublish:
			next.UnpublishedAt = ""
		case ActionRetire:
			next.RetiredAt = now
		case ActionRestore:
			next.RetiredAt = ""
			next.ArchivedAt = ""
			if next.PausedAt == "" {
				next.PausedAt = now
			}
			if next.UnpublishedAt == "" {
				next.UnpublishedAt = now
			}
			if next.SavedOPML == nil {
				value := opmlPreference
				next.SavedOPML = &value
			}
		}
		var saved any
		if next.SavedOPML != nil {
			if *next.SavedOPML {
				saved = 1
			} else {
				saved = 0
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE feeds SET paused_at = ?, archived_at = ?, unpublished_at = ?, saved_opml = ?, retired_at = ?, revision = revision + 1, updated_at = ? WHERE id = ? AND revision = ?`,
			next.PausedAt, next.ArchivedAt, next.UnpublishedAt, saved, next.RetiredAt, now, id, expected)
		if err != nil {
			return err
		}
		changed, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if changed != 1 {
			return fmt.Errorf("feed lifecycle change updated no rows: %w", ErrRevisionConflict)
		}
		next.Revision++
		state = next
		return recordSignal(ctx, tx, event)
	}, Event{Kind: "signal.event", Payload: []byte(event.ID)})
	if err != nil {
		return FeedLifecycle{}, err
	}
	return state, nil
}

// SetFeedRetired keeps the P7-4 retire/restore entry point. Restore now deliberately restores
// the feed paused and unpublished, keeping any saved OPML preference; the controller supplies
// the configured preference through ApplyFeedAction.
func (s *Store) SetFeedRetired(ctx context.Context, id string, expected int64, retire bool) (FeedLifecycle, error) {
	action := ActionRestore
	if retire {
		action = ActionRetire
	}
	return s.ApplyFeedActionWithPreference(ctx, id, expected, action, false)
}
