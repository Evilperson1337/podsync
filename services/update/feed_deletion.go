package update

import (
	"context"
	"os"
	"path/filepath"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

	"github.com/mxpv/podsync/pkg/archive"
	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/model"
)

// FeedFile is a stored object that belongs to one feed.
type FeedFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// FeedData is what a feed holds outside the management store: its files in storage (published
// RSS, media, and anything else under its folder), its episode records and its storage findings.
type FeedData struct {
	Files    []FeedFile        `json:"files"`
	Bytes    int64             `json:"bytes"`
	Episodes int               `json:"episodes"`
	Findings []archive.Finding `json:"findings"`
}

// feedObject reports whether storage object name belongs to feed id: its RSS at <id>.xml, or
// anything under <id>/.
func feedObject(id, name string) bool {
	return archive.FeedObject(id, name)
}

// FeedData lists what permanent deletion of feed id removes outside the management store. It
// reads under the feed's lock and changes nothing.
func (u *Manager) FeedData(ctx context.Context, feedID string) (FeedData, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	return u.feedDataLocked(ctx, feedID)
}

// ErrFeedDataBlocked means storage findings forbid deleting the feed's data.
var ErrFeedDataBlocked = errors.New("feed deletion blocked by storage findings")

func (u *Manager) feedDataLocked(ctx context.Context, feedID string) (FeedData, error) {
	storage, ok := u.fs.(fs.ArchiveStorage)
	if !ok {
		return FeedData{}, &AudioRequestError{Message: "this storage backend cannot list a feed's files"}
	}
	objects, err := storage.ListObjects(ctx)
	if err != nil {
		return FeedData{}, err
	}
	data := FeedData{Files: []FeedFile{}, Findings: []archive.Finding{}}
	for _, object := range objects {
		if feedObject(feedID, object.Name) {
			data.Files = append(data.Files, FeedFile{Name: object.Name, Size: object.Size})
			data.Bytes += object.Size
		}
	}
	err = u.db.WalkEpisodes(ctx, feedID, func(*model.Episode) error {
		data.Episodes++
		return nil
	})
	if err != nil {
		return FeedData{}, err
	}
	index, err := u.archiveIndex(ctx)
	if err != nil {
		return FeedData{}, err
	}
	data.Findings = index.Classify(objects, feedID)
	return data, nil
}

// DeleteFeedData permanently removes feed id's data outside the management store, under the
// feed's lock: the Audiobookshelf copies Podsync linked for it, then its published RSS, then the
// rest of its files, then its episode records. Each step skips what is already gone, so running
// it again after a stop partway finishes the job. Nothing outside the feed's names is touched.
// Blocking findings (shared, protected, staged or unknown objects) refuse the deletion before any
// change.
func (u *Manager) DeleteFeedData(ctx context.Context, feedID string) error {
	unlock := u.lockFeed(feedID)
	defer unlock()
	data, err := u.feedDataLocked(ctx, feedID)
	if err != nil {
		return err
	}
	if blocking := archive.BlockingFindings(data.Findings); len(blocking) > 0 {
		return errors.Wrapf(ErrFeedDataBlocked, "resolve %s", blocking[0].Reason)
	}
	if config := u.currentFeeds()[feedID]; u.audiobookshelfEnabled(config) {
		var failed *multierror.Error
		if err := u.db.WalkEpisodes(ctx, feedID, func(episode *model.Episode) error {
			if err := u.removeFromAudiobookshelf(ctx, config, episode, feed.EpisodeName(config, episode)); err != nil {
				failed = multierror.Append(failed, errors.Wrapf(err, "remove Audiobookshelf copy of episode %s", episode.ID))
			}
			return nil
		}); err != nil {
			return err
		}
		if err := failed.ErrorOrNil(); err != nil {
			return err
		}
	}
	// The RSS goes first, so no subscriber reads a feed whose media is already gone.
	if err := u.deleteObject(ctx, feedID+".xml"); err != nil {
		return err
	}
	for _, file := range data.Files {
		if err := u.deleteObject(ctx, file.Name); err != nil {
			return err
		}
	}
	if local, ok := u.fs.(*fs.Local); ok {
		removeEmptyDirs(filepath.Join(local.RootDir(), feedID))
	}
	return errors.Wrap(u.db.DeleteFeed(ctx, feedID), "delete episode records")
}

func (u *Manager) deleteObject(ctx context.Context, name string) error {
	if err := u.fs.Delete(ctx, name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.Wrapf(err, "delete %s", name)
	}
	return nil
}

// removeEmptyDirs removes dir and the folders under it when no file is left in them. A folder
// that still holds something stays.
func removeEmptyDirs(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			removeEmptyDirs(filepath.Join(dir, entry.Name()))
		}
	}
	_ = os.Remove(dir)
}
