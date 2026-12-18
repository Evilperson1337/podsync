package mgmtstore

import (
	"context"
	"database/sql"
	"strings"

	"github.com/pkg/errors"
)

var (
	// ErrProfileNotFound means no audio profile has that ID.
	ErrProfileNotFound = errors.New("audio profile not found")
	// ErrProfileExists means another audio profile already has that name.
	ErrProfileExists = errors.New("an audio profile with that name already exists")
	// ErrProfileChanged means the profile was edited since the caller read it.
	ErrProfileChanged = errors.New("the audio profile changed since it was loaded")
)

// AudioProfile is a named set of audio processing settings. Settings is opaque JSON to the store.
type AudioProfile struct {
	ID        int64
	Name      string
	Settings  []byte
	Revision  int64
	UpdatedAt string
}

// FeedProfile records which profile a feed's processing settings were last copied from, and at
// which profile revision. It is provenance only: the feed holds its own copy of the values.
type FeedProfile struct {
	FeedID          string
	ProfileID       int64
	ProfileName     string
	CopiedRevision  int64
	ProfileRevision int64 // the profile's revision now
	CopiedAt        string
}

const profileColumns = `id, name, settings, revision, updated_at`

func scanProfile(row interface{ Scan(...any) error }) (AudioProfile, error) {
	var p AudioProfile
	var settings string
	if err := row.Scan(&p.ID, &p.Name, &settings, &p.Revision, &p.UpdatedAt); err != nil {
		return AudioProfile{}, err
	}
	p.Settings = []byte(settings)
	return p, nil
}

// AudioProfiles lists every profile by name.
func (s *Store) AudioProfiles(ctx context.Context) ([]AudioProfile, error) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+profileColumns+` FROM audio_profiles ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, errors.Wrap(err, "list audio profiles")
	}
	defer rows.Close()
	profiles := []AudioProfile{}
	for rows.Next() {
		p, err := scanProfile(rows)
		if err != nil {
			return nil, errors.Wrap(err, "read audio profile")
		}
		profiles = append(profiles, p)
	}
	return profiles, rows.Err()
}

// AudioProfile returns one profile, or ErrProfileNotFound.
func (s *Store) AudioProfile(ctx context.Context, id int64) (AudioProfile, error) {
	p, err := scanProfile(s.db().QueryRowContext(ctx, `SELECT `+profileColumns+` FROM audio_profiles WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return AudioProfile{}, ErrProfileNotFound
	}
	return p, errors.Wrap(err, "read audio profile")
}

// CreateAudioProfile adds a profile at revision 1.
func (s *Store) CreateAudioProfile(ctx context.Context, name string, settings []byte) (AudioProfile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AudioProfile{}, errors.New("an audio profile needs a name")
	}
	result, err := s.db().ExecContext(ctx, `INSERT INTO audio_profiles (name, settings, revision, updated_at) VALUES (?, ?, 1, ?)`,
		name, string(settings), s.timestamp())
	if isUniqueViolation(err) {
		return AudioProfile{}, ErrProfileExists
	}
	if err != nil {
		return AudioProfile{}, errors.Wrap(err, "create audio profile")
	}
	id, err := result.LastInsertId()
	if err != nil {
		return AudioProfile{}, errors.Wrap(err, "create audio profile")
	}
	return s.AudioProfile(ctx, id)
}

// UpdateAudioProfile replaces a profile's name and settings when it is still at revision. Feeds
// that copied the profile keep their own values.
func (s *Store) UpdateAudioProfile(ctx context.Context, id, revision int64, name string, settings []byte) (AudioProfile, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AudioProfile{}, errors.New("an audio profile needs a name")
	}
	result, err := s.db().ExecContext(ctx, `UPDATE audio_profiles SET name = ?, settings = ?, revision = revision + 1, updated_at = ? WHERE id = ? AND revision = ?`,
		name, string(settings), s.timestamp(), id, revision)
	if isUniqueViolation(err) {
		return AudioProfile{}, ErrProfileExists
	}
	if err != nil {
		return AudioProfile{}, errors.Wrap(err, "update audio profile")
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		if _, missing := s.AudioProfile(ctx, id); errors.Is(missing, ErrProfileNotFound) {
			return AudioProfile{}, ErrProfileNotFound
		}
		return AudioProfile{}, ErrProfileChanged
	}
	return s.AudioProfile(ctx, id)
}

// DeleteAudioProfile removes a profile and the provenance of feeds that copied it. Their settings
// stay as they are.
func (s *Store) DeleteAudioProfile(ctx context.Context, id int64) error {
	result, err := s.db().ExecContext(ctx, `DELETE FROM audio_profiles WHERE id = ?`, id)
	if err != nil {
		return errors.Wrap(err, "delete audio profile")
	}
	if changed, err := result.RowsAffected(); err != nil || changed == 0 {
		return ErrProfileNotFound
	}
	return nil
}

// FeedProfile returns the profile a feed last copied. ok is false when it copied none, or the
// profile was deleted since.
func (s *Store) FeedProfile(ctx context.Context, feedID string) (FeedProfile, bool, error) {
	var f FeedProfile
	err := s.db().QueryRowContext(ctx, `
		SELECT fp.feed_id, fp.profile_id, p.name, fp.profile_revision, p.revision, fp.copied_at
		FROM feed_profiles fp JOIN audio_profiles p ON p.id = fp.profile_id
		WHERE fp.feed_id = ?`, feedID).
		Scan(&f.FeedID, &f.ProfileID, &f.ProfileName, &f.CopiedRevision, &f.ProfileRevision, &f.CopiedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return FeedProfile{}, false, nil
	}
	if err != nil {
		return FeedProfile{}, false, errors.Wrap(err, "read feed profile")
	}
	return f, true, nil
}

// RecordFeedProfile notes that a feed copied profile at its current revision. The feed must exist.
func (s *Store) RecordFeedProfile(ctx context.Context, feedID string, profile AudioProfile) error {
	_, err := s.db().ExecContext(ctx, `
		INSERT INTO feed_profiles (feed_id, profile_id, profile_revision, copied_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (feed_id) DO UPDATE SET profile_id = excluded.profile_id, profile_revision = excluded.profile_revision, copied_at = excluded.copied_at`,
		feedID, profile.ID, profile.Revision, s.timestamp())
	return errors.Wrapf(err, "record profile of feed %s", feedID)
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
