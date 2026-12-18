package override

import (
	"context"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/model"
)

// Reader supplies the manual layer for a feed, including its episodes.
type Reader interface {
	ListOverrides(context.Context, string) ([]Override, error)
}

// ReadStorage applies manual values only on reads. Use this for presentation and publication,
// never as the updater's storage: its writes must see the original synced records.
type ReadStorage struct {
	db.Storage
	Overrides Reader
}

func (s ReadStorage) overrides(ctx context.Context, feedID string) (Set, error) {
	if s.Overrides == nil {
		return Set{}, nil
	}
	items, err := s.Overrides.ListOverrides(ctx, feedID)
	if err != nil {
		return Set{}, err
	}
	return NewSet(items), nil
}

func (s ReadStorage) GetFeed(ctx context.Context, feedID string) (*model.Feed, error) {
	f, err := s.Storage.GetFeed(ctx, feedID)
	if err != nil {
		return nil, err
	}
	set, err := s.overrides(ctx, feedID)
	if err != nil {
		return nil, err
	}
	f, _ = set.Apply(f, nil)
	return f, nil
}

func (s ReadStorage) GetEpisode(ctx context.Context, feedID, episodeID string) (*model.Episode, error) {
	e, err := s.Storage.GetEpisode(ctx, feedID, episodeID)
	if err != nil {
		return nil, err
	}
	set, err := s.overrides(ctx, feedID)
	if err != nil {
		return nil, err
	}
	return set.ApplyEpisode(e), nil
}

func (s ReadStorage) WalkFeeds(ctx context.Context, cb func(*model.Feed) error) error {
	return s.Storage.WalkFeeds(ctx, func(f *model.Feed) error {
		set, err := s.overrides(ctx, f.ID)
		if err != nil {
			return err
		}
		f, _ = set.Apply(f, nil)
		return cb(f)
	})
}

func (s ReadStorage) WalkEpisodes(ctx context.Context, feedID string, cb func(*model.Episode) error) error {
	set, err := s.overrides(ctx, feedID)
	if err != nil {
		return err
	}
	return s.Storage.WalkEpisodes(ctx, feedID, func(e *model.Episode) error {
		return cb(set.ApplyEpisode(e))
	})
}
