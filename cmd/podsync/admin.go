package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/term"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
)

// adminRuntime exposes the running configuration and schedule to the admin interface.
type adminRuntime struct {
	reloader *configReloader
	schedule *feedSchedule
	queue    watchedEnqueuer
	gate     *restoregate.Gate
	// sessions reports what updates learned about the Rumble session; nil reports nothing.
	sessions rumbleSessionChecker
	// hostname is the public base URL feeds are served under. The server section needs a restart
	// to change, so the value Podsync started with is the one in use.
	hostname string
}

func (r adminRuntime) restorePaused() bool { return r.gate != nil && r.gate.Active() }

// watchedEnqueuer queues a feed update that a caller follows; implemented by update.Scheduler.
type watchedEnqueuer interface {
	EnqueueWatched(cfg *feed.Config, w update.RunWatcher) bool
	LifecycleSequence(id string) uint64
	EnqueueIfLifecycleSequence(cfg *feed.Config, w update.RunWatcher, sequence uint64) bool
}

// The schedule finds these through type assertions. A missing method would silently drop the
// retirement guard, so the adapter must provide them.
var (
	_ feedEnqueuer      = scheduledUpdates{}
	_ lifecycleEnqueuer = scheduledUpdates{}
)

// scheduledUpdates queues the updates the schedule starts and follows each as an operation owned
// by the system, the same operation an "Update now" of the feed would follow.
type scheduledUpdates struct {
	ops   *operation.Registry
	queue watchedEnqueuer
	gate  *restoregate.Gate
}

func (s scheduledUpdates) restorePaused() bool { return s.gate != nil && s.gate.Active() }

func (s scheduledUpdates) Enqueue(cfg *feed.Config) bool {
	if s.restorePaused() {
		return false
	}
	_, queued, _ := admin.FollowFeedUpdate(s.ops, cfg.ID, operation.OwnerSystem, func(watch update.RunWatcher) (bool, error) {
		return s.queue.EnqueueWatched(cfg, watch), nil
	})
	return queued
}

// EnqueueIfLifecycleSequence queues the initial update of a feed only while its retirement
// generation is unchanged, and follows it as an operation like any scheduled update.
func (s scheduledUpdates) EnqueueIfLifecycleSequence(cfg *feed.Config, sequence uint64) bool {
	if s.restorePaused() {
		return false
	}
	_, queued, _ := admin.FollowFeedUpdate(s.ops, cfg.ID, operation.OwnerSystem, func(watch update.RunWatcher) (bool, error) {
		return s.queue.EnqueueIfLifecycleSequence(cfg, watch, sequence), nil
	})
	return queued
}

func (s scheduledUpdates) LifecycleSequence(id string) uint64 {
	return s.queue.LifecycleSequence(id)
}

func (s scheduledUpdates) InFlightFeed(id string) bool {
	if queue, ok := s.queue.(interface{ InFlightFeed(string) bool }); ok {
		return queue.InFlightFeed(id)
	}
	return false
}

// rumbleSessionChecker is the part of update.Manager that reports Rumble session checks.
type rumbleSessionChecker interface {
	LastRumbleSessionCheck() (update.RumbleSessionCheck, bool)
}

// RumbleSession reports the configured Rumble cookies file and the last update's check of it.
func (r adminRuntime) RumbleSession() admin.RumbleSession {
	session := admin.RumbleSession{CookiesFile: r.reloader.Current().Providers.Rumble.CookiesFile}
	if r.sessions != nil {
		if check, ok := r.sessions.LastRumbleSessionCheck(); ok {
			session.LastCheck = &admin.RumbleSessionCheck{CheckedAt: check.CheckedAt, FeedID: check.FeedID, PremiumAccess: check.PremiumAccess}
		}
	}
	return session
}

// UpdateNow queues an immediate update through the scheduler, which merges duplicate requests
// and tells watch how the update goes.
func (r adminRuntime) UpdateNow(feedID string, watch update.RunWatcher) (bool, error) {
	if r.restorePaused() {
		return false, admin.ErrRestoreInProgress
	}
	cfg := r.reloader.Current()
	feedConfig, ok := cfg.Feeds[feedID]
	if !ok {
		return false, errors.Wrapf(admin.ErrFeedNotFound, "%q", feedID)
	}
	if r.schedule.Stopped(feedID) {
		return false, admin.ErrFeedRetired
	}
	if blocked, ok := r.queue.(interface{ Blocked(string) bool }); ok && blocked.Blocked(feedID) {
		return false, admin.ErrFeedRetired
	}
	return r.queue.EnqueueWatched(feedConfig, watch), nil
}

// Feeds lists the currently configured feeds along with their cron schedule and, when the
// scheduler has already registered them, the next scheduled run time.
func (r adminRuntime) Feeds() []admin.FeedRuntime {
	cfg := r.reloader.Current()
	feeds := make([]admin.FeedRuntime, 0, len(cfg.Feeds))
	for id, feedConfig := range cfg.Feeds {
		state := r.schedule.State(id)
		runtime := admin.FeedRuntime{
			Config:      feedConfig,
			Schedule:    feedCronSchedule(feedConfig),
			Retired:     state.Retired(),
			Paused:      state.Paused(),
			Archived:    state.Archived(),
			Unpublished: state.Unpublished(),
		}
		if runtime.Stopped() {
			runtime.Schedule = ""
		}
		if r.hostname != "" {
			runtime.RSSURL = feed.XMLURL(r.hostname, id)
		}
		if scheduled, ok := r.schedule.Lookup(id); ok && !runtime.Stopped() {
			runtime.Schedule = scheduled.Spec
			runtime.NextRun = scheduled.NextRun
		}
		feeds = append(feeds, runtime)
	}
	return feeds
}

// runHashPassword prints a bcrypt hash for admin.password_hash. On a terminal it prompts twice
// without echo; otherwise it reads one line from stdin, for scripting.
func runHashPassword(stdin *os.File, stdout, stderr io.Writer) error {
	var password string
	if term.IsTerminal(int(stdin.Fd())) {
		fmt.Fprint(stderr, "Admin password: ")
		first, err := term.ReadPassword(int(stdin.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return errors.Wrap(err, "failed to read password")
		}
		fmt.Fprint(stderr, "Repeat password: ")
		second, err := term.ReadPassword(int(stdin.Fd()))
		fmt.Fprintln(stderr)
		if err != nil {
			return errors.Wrap(err, "failed to read password")
		}
		if string(first) != string(second) {
			return errors.New("passwords do not match")
		}
		password = string(first)
	} else {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil && err != io.EOF {
			return errors.Wrap(err, "failed to read password")
		}
		password = strings.TrimRight(line, "\r\n")
	}

	hash, err := hashAdminPassword(password)
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, hash)
	fmt.Fprintln(stderr, "Add it to your configuration:\n\n[admin]\nauth = \"password\"\npassword_hash = \""+hash+"\"")
	return nil
}

func hashAdminPassword(password string) (string, error) {
	return admin.HashPassword(password)
}
