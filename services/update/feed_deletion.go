package update

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/hashicorp/go-multierror"
	"github.com/pkg/errors"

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
// RSS, media, and anything else under its folder) and its episode records.
type FeedData struct {
	Files    []FeedFile `json:"files"`
	Bytes    int64      `json:"bytes"`
	Episodes int        `json:"episodes"`
}

// feedObject reports whether storage object name belongs to feed id: its RSS at <id>.xml, or
// anything under <id>/. A feed ID has no slash or dot, so another feed's names never match.
func feedObject(id, name string) bool {
	return name == id+".xml" || strings.HasPrefix(name, id+"/")
}

// FeedData lists what permanent deletion of feed id removes outside the management store. It
// reads under the feed's lock and changes nothing.
func (u *Manager) FeedData(ctx context.Context, feedID string) (FeedData, error) {
	unlock := u.lockFeed(feedID)
	defer unlock()
	return u.feedDataLocked(ctx, feedID)
}

func (u *Manager) feedDataLocked(ctx context.Context, feedID string) (FeedData, error) {
	storage, ok := u.fs.(fs.ArchiveStorage)
	if !ok {
		return FeedData{}, &AudioRequestError{Message: "this storage backend cannot list a feed's files"}
	}
	objects, err := storage.ListObjects(ctx)
	if err != nil {
		return FeedData{}, err
	}
	data := FeedData{Files: []FeedFile{}}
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
	return data, err
}

// DeleteFeedData permanently removes feed id's data outside the management store, under the
// feed's lock: the Audiobookshelf copies Podsync linked for it, then its published RSS, then the
// rest of its files, then its episode records. Each step skips what is already gone, so running
// it again after a stop partway finishes the job. Nothing outside the feed's names is touched.
func (u *Manager) DeleteFeedData(ctx context.Context, feedID string) error {
	unlock := u.lockFeed(feedID)
	defer unlock()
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
	data, err := u.feedDataLocked(ctx, feedID)
	if err != nil {
		return err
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
