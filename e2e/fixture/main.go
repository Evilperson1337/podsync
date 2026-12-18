// Command browserfixture prepares the deterministic fixture used by the Playwright browser suite.
//
// It writes a synthetic configuration and an age key for the Recovery Vault, and after Podsync
// has imported the configuration it seeds the management store, the episode database, media
// files, publication snapshots, history, metadata reviews, signals and incidents, an audio
// profile, an Engine Room version, and a retired feed. Every value is invented; no provider is
// contacted and no developer configuration or data is read.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"filippo.io/age"
	"golang.org/x/crypto/bcrypt"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/override"
	"github.com/mxpv/podsync/pkg/signal"
	"github.com/mxpv/podsync/services/update"
)

// Password is the synthetic administrator password the browser suite uses to sign in.
const Password = "PodsyncBrowserSuite123!"

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: browserfixture init DIR PUBLIC_PORT ADMIN_PORT | seed DIR")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "init":
		if len(os.Args) != 5 {
			err = fmt.Errorf("init needs DIR PUBLIC_PORT ADMIN_PORT")
		} else {
			var publicPort, adminPort int
			_, err = fmt.Sscanf(os.Args[3], "%d", &publicPort)
			if err == nil {
				_, err = fmt.Sscanf(os.Args[4], "%d", &adminPort)
			}
			if err == nil {
				err = initFixture(os.Args[2], publicPort, adminPort)
			}
		}
	case "seed":
		err = seedFixture(os.Args[2])
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "browserfixture:", err)
		os.Exit(1)
	}
}

func initFixture(dir string, publicPort, adminPort int) error {
	for _, sub := range []string{"keys", "vault", "data", "db/episodes", "engines"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
	}
	if err := os.Chmod(filepath.Join(dir, "vault"), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(filepath.Join(dir, "keys"), 0o700); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(Password), bcrypt.MinCost)
	if err != nil {
		return err
	}
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		return err
	}
	identityPath := filepath.Join(dir, "keys", "identity.txt")
	if err := os.WriteFile(identityPath, []byte(identity.String()+"\n"), 0o600); err != nil {
		return err
	}
	dataDir := filepath.Join(dir, "data")
	config := fmt.Sprintf(`# Synthetic fixture for the Playwright browser suite. Every value is invented.
[server]
hostname = "http://127.0.0.1:%d"
port = %d
bind_address = "127.0.0.1"

[storage]
type = "local"

[storage.local]
data_dir = %q

[database]
dir = %q
management_file = %q

[admin]
enabled = true
bind_address = "127.0.0.1"
port = %d
auth = "password"
username = "admin"
password_hash = %q

[downloader]
self_update = false

[recovery]
directory = %q
recipient = %q
identity_file = %q

[cleanup]
keep_last = 10

[tokens]
youtube = "synthetic-youtube-key"

# Explicit cron schedules prevent the first-start update, so no provider is contacted.
[feeds."news.daily"]
url = "https://www.youtube.com/channel/UC-SYNTHETIC-NEWS"
cron_schedule = "0 0 1 1 *"
format = "audio"
page_size = 20

[feeds."news.daily".custom]
title = "Morning News"
author = "Ada Lovelace"
category = "News"
description = "Synthetic morning news show for the browser suite."

[feeds.talk]
url = "https://rumble.com/c/SYNTHETIC-TALK"
cron_schedule = "0 0 1 1 *"
format = "audio"

[feeds.talk.custom]
title = "Talk Daily"
author = "Rumble Host"
category = "Talk"

[feeds.quiet]
url = "https://www.youtube.com/channel/UC-SYNTHETIC-QUIET"
cron_schedule = "0 0 1 1 *"
format = "video"

[feeds.quiet.custom]
title = "Quiet Channel"
author = "Quiet Author"
category = "Arts"

[feeds."retired-show"]
url = "https://vimeo.com/channels/SYNTHETIC-RETIRED"
cron_schedule = "0 0 1 1 *"
format = "audio"

[feeds."retired-show".custom]
title = "Retired Show"
author = "Former Host"
category = "History"
`, publicPort, publicPort, dataDir, filepath.Join(dir, "db", "episodes"), filepath.Join(dir, "db", "management.sqlite"),
		adminPort, string(hash), filepath.Join(dir, "vault"), identity.Recipient().String(), identityPath)
	return os.WriteFile(filepath.Join(dir, "config.toml"), []byte(config), 0o600)
}

func seedFixture(dir string) error {
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(dir, "db", "management.sqlite"))
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	database, err := db.NewBadger(&db.Config{Dir: filepath.Join(dir, "db", "episodes")})
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	now := time.Now().UTC()
	if err := seedDatabase(ctx, database, dir, now); err != nil {
		return err
	}
	return seedStore(ctx, store, dir, now)
}

func seedDatabase(ctx context.Context, database *db.Badger, dir string, now time.Time) error {
	media := func(feedID, name string, content []byte) error {
		path := filepath.Join(dir, "data", feedID, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return os.WriteFile(path, content, 0o644)
	}
	newsMedia := []byte("synthetic audio for the morning briefing")
	news2Media := []byte("synthetic audio for markets and weather")
	talkMedia := []byte("synthetic audio for talk daily")
	retiredMedia := []byte("synthetic audio for the retired show")
	if err := media("news.daily", "ep 1.mp3", newsMedia); err != nil {
		return err
	}
	if err := media("news.daily", "ep-2.mp3", news2Media); err != nil {
		return err
	}
	if err := media("talk", "talk-1.mp3", talkMedia); err != nil {
		return err
	}
	if err := media("retired-show", "r-1.mp3", retiredMedia); err != nil {
		return err
	}
	for id, text := range map[string]string{
		"news.daily":   "<rss><channel><title>Morning News</title></channel></rss>\n",
		"talk":         "<rss><channel><title>Talk Daily</title></channel></rss>\n",
		"retired-show": "<rss><channel><title>Retired Show</title></channel></rss>\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, "data", id+".xml"), []byte(text), 0o644); err != nil {
			return err
		}
	}
	news := &model.Feed{
		ID: "news.daily", Provider: model.ProviderYoutube, LinkType: model.TypeChannel, Format: model.FormatAudio,
		Quality: model.QualityHigh, PageSize: 20, Title: "Morning News", Author: "Ada Lovelace",
		ItemURL: "https://www.youtube.com/channel/UC-SYNTHETIC-NEWS", CreatedAt: now.Add(-90 * 24 * time.Hour),
		UpdatedAt: now.Add(-2 * time.Hour), LastSuccessAt: now.Add(-2 * time.Hour),
		Episodes: []*model.Episode{
			{
				ID: "ep 1", Title: "The morning briefing", Description: "First synthetic paragraph.\n\nSecond synthetic paragraph.",
				Link: "https://example.test/episodes/1", PubDate: now.Add(-1 * time.Hour), Duration: 1800, Size: int64(len(newsMedia)),
				Status: model.EpisodePublished, Order: "1", Author: "Ada Lovelace", Diagnostics: map[string]string{"fixture": "synthetic"},
			},
			{
				ID: "ep-2", Title: "Markets and weather", Description: "Another synthetic episode.", PubDate: now.Add(-26 * time.Hour),
				Duration: 1200, Size: int64(len(news2Media)), Status: model.EpisodePublished, Order: "2",
			},
			{
				ID: "ep-3", Title: "Interview with a synthetic guest", Description: "A failed synthetic download.", PubDate: now.Add(-50 * time.Hour),
				Duration: 900, Status: model.EpisodeError, Order: "3", LastError: `Get "https://youtube.googleapis.com/youtube/v3/videos?key=SYNTHETIC-NEWS-KEY&id=3": 403`,
				LastErrorAt: now.Add(-49 * time.Hour), RetryCount: 1, FailureCategory: model.FailureCategoryProvider,
				ReasonCode: model.ReasonDownloadFailed, Reason: "download failed",
			},
			{
				ID: "ep-4", Title: "Weekly roundup", Description: "Removed by cleanup in the fixture.", PubDate: now.Add(-74 * time.Hour),
				Duration: 600, Status: model.EpisodeCleaned, Order: "4",
			},
			{
				ID: "ep-5", Title: "Premium segment", Description: "Waiting for an entitled session.", PubDate: now.Add(-98 * time.Hour),
				Status: model.EpisodeNew, Order: "5", ReasonCode: model.ReasonEntitlementRequired, AccessLevel: model.AccessPremium,
			},
		},
	}
	talk := &model.Feed{
		ID: "talk", Provider: model.ProviderRumble, LinkType: model.TypeChannel, Format: model.FormatAudio,
		Quality: model.QualityHigh, PageSize: 20, Title: "Talk Daily", Author: "Rumble Host",
		ItemURL: "https://rumble.com/c/SYNTHETIC-TALK", CreatedAt: now.Add(-60 * 24 * time.Hour),
		UpdatedAt: now.Add(-30 * time.Minute), LastSuccessAt: now.Add(-4 * time.Hour), LastFailureAt: now.Add(-30 * time.Minute),
		LastFailure: `Get "https://rumble.com/api?key=SYNTHETIC-TALK-KEY": 503`,
		Episodes: []*model.Episode{
			{
				ID: "talk-1", Title: "Talk episode one", Description: "Synthetic talk episode.", PubDate: now.Add(-5 * time.Hour),
				Duration: 2400, Size: int64(len(talkMedia)), Status: model.EpisodePublished, Order: "1",
			},
			{
				ID: "talk-2", Title: "Talk episode two", Description: "Failed synthetic talk episode.", PubDate: now.Add(-29 * time.Hour),
				Status: model.EpisodeError, Order: "2", LastError: "extractor returned no media", FailureCategory: model.FailureCategoryProvider,
			},
		},
	}
	retired := &model.Feed{
		ID: "retired-show", Provider: model.ProviderVimeo, LinkType: model.TypeChannel, Format: model.FormatAudio,
		Quality: model.QualityHigh, PageSize: 20, Title: "Retired Show", Author: "Former Host",
		ItemURL: "https://vimeo.com/channels/SYNTHETIC-RETIRED", CreatedAt: now.Add(-300 * 24 * time.Hour),
		UpdatedAt: now.Add(-10 * 24 * time.Hour), LastSuccessAt: now.Add(-10 * 24 * time.Hour),
		Episodes: []*model.Episode{
			{
				ID: "r-1", Title: "The final episode", Description: "Synthetic retired episode.", PubDate: now.Add(-11 * 24 * time.Hour),
				Duration: 1200, Size: int64(len(retiredMedia)), Status: model.EpisodePublished, Order: "1",
			},
		},
	}
	for _, f := range []*model.Feed{news, talk, retired} {
		if err := database.AddFeed(ctx, f.ID, f); err != nil {
			return err
		}
	}
	return nil
}

func seedStore(ctx context.Context, store *mgmtstore.Store, dir string, now time.Time) error {
	// An Engine Room version and empty-ish history, with the deployment binary still running.
	engineBinary := filepath.Join(dir, "engines", "2026.06.01", "yt-dlp")
	if runtime.GOOS == "windows" {
		engineBinary += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(engineBinary), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(engineBinary, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		return err
	}
	if err := store.ApplyEngineChange(ctx, mgmtstore.EngineChange{
		Install: &mgmtstore.EngineVersion{ID: "2026.06.01", SHA256: strings.Repeat("a", 64), InstalledAt: now.Add(-24 * time.Hour)},
		Active:  mgmtstore.EngineSystem,
		Events: []mgmtstore.EngineEvent{
			{Action: mgmtstore.EngineInstalled, Version: "2026.06.01", Actor: "self-update", Detail: "synthetic fixture downloader version"},
			{Action: mgmtstore.EngineRolledBack, Version: mgmtstore.EngineSystem, Previous: "2026.06.01", Actor: "admin", Detail: "synthetic fixture rollback"},
		},
	}); err != nil {
		return err
	}

	profileSettings, err := json.Marshal(map[string]any{
		"custom.sponsorblock.enabled":    true,
		"custom.sponsorblock.categories": []string{"sponsor"},
		"custom.sponsorblock.min_votes":  1,
		"silence.enabled":                true,
	})
	if err != nil {
		return err
	}
	profile, err := store.CreateAudioProfile(ctx, "Speech cleanup", profileSettings)
	if err != nil {
		return err
	}
	if err := store.RecordFeedProfile(ctx, "news.daily", profile); err != nil {
		return err
	}

	if err := store.SetReviewEnabled(ctx, "news.daily", true); err != nil {
		return err
	}
	if err := store.SaveReviewCandidates(ctx, "news.daily", nil, []mgmtstore.Review{
		{Target: override.Target{FeedID: "news.daily", EpisodeID: "ep 1"}, Field: override.FieldTitle, SourceValue: "The morning briefing", CandidateValue: "Morning Briefing (RSS)"},
		{Target: override.Target{FeedID: "news.daily", EpisodeID: "ep-3"}, Field: override.FieldDescription, SourceValue: "A failed synthetic download.", CandidateValue: "RSS description for the failed episode"},
	}); err != nil {
		return err
	}

	if _, err := store.ChangeEpisodePolicy(ctx, "news.daily", "ep 1", "protect", "fixture-admin", 0); err != nil {
		return err
	}
	if _, err := store.ChangeEpisodePolicy(ctx, "news.daily", "ep-2", "unpublish", "fixture-admin", 0); err != nil {
		return err
	}

	if err := store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: "exec-fixture-1", FeedID: "news.daily", Event: "started", Detail: "fixture update started"}); err != nil {
		return err
	}
	if err := store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: "exec-fixture-1", FeedID: "news.daily", EpisodeID: "ep 1", ReasonCode: model.ReasonAlreadyDownloaded, Reason: "already downloaded", Source: model.DecisionSourceAutomatic}); err != nil {
		return err
	}
	if err := store.AppendExecutionEvent(ctx, mgmtstore.ExecutionEvent{ExecutionID: "exec-fixture-1", FeedID: "news.daily", Event: "succeeded", Detail: "fixture update finished"}); err != nil {
		return err
	}
	downloadEvidence, err := json.Marshal(model.Evidence{
		Kind: "download", Outcome: "succeeded", ReasonCode: "downloaded",
		Download: &model.DownloadEvidence{
			Downloader: model.DownloaderEvidence{Binary: "/usr/bin/yt-dlp", Version: "2026.12.12", Dependencies: []string{"ffmpeg 6.1"}, TimeoutSeconds: 600},
			Args:       []string{"--extract-audio", "--audio-format", "mp3", "--format", "bestaudio", "--output", "<temporary>/ep 1.mp3", "https://example.com/ep1"},
			Settings: model.DownloadSettings{
				FeedID: "news.daily", Provider: "youtube", SourceURL: "https://example.com/news", MediaURL: "https://example.com/ep1",
				Format: "audio", Quality: "high", PageSize: 50, PlaylistSort: "asc", Filters: model.FilterSnapshot{MaxDuration: 3600},
			},
		},
	})
	if err != nil {
		return err
	}
	if err := store.AppendExecutionEvidence(ctx, mgmtstore.ExecutionEvidence{ExecutionID: "exec-fixture-1", FeedID: "news.daily", EpisodeID: "ep 1", Kind: "download", Outcome: "succeeded", Payload: downloadEvidence}); err != nil {
		return err
	}
	hookEvidence, err := json.Marshal(model.Evidence{
		Kind: "hook", Outcome: "failed", Error: "hook failed https://hook.example/notify?…",
		FailureCategory: model.FailureCategoryHook, ReasonCode: model.ReasonHookFailed,
		Hook: &model.HookEvidence{List: "post_episode_download", Index: 0, Name: "notify", Mode: "direct", TimeoutSeconds: 30, Outcome: "failed",
			Error: "hook failed https://hook.example/notify?…", FailureCategory: model.FailureCategoryHook, ReasonCode: model.ReasonHookFailed},
	})
	if err != nil {
		return err
	}
	if err := store.AppendExecutionEvidence(ctx, mgmtstore.ExecutionEvidence{ExecutionID: "exec-fixture-1", FeedID: "news.daily", EpisodeID: "ep 1", Kind: "hook", Outcome: "failed", Payload: hookEvidence}); err != nil {
		return err
	}
	if err := store.AppendEpisodeDecision(ctx, mgmtstore.EpisodeDecision{ExecutionID: "exec-fixture-1", FeedID: "news.daily", EpisodeID: "ep 1", ReasonCode: model.ReasonHookFailed, Reason: "post_episode_download hook 1 failed", Source: model.DecisionSourceError, FailureCategory: model.FailureCategoryHook}); err != nil {
		return err
	}
	finished := now.Add(-2 * time.Hour)
	jobPayload, err := json.Marshal(update.SignatureJob{
		ID: "job-fixture-1", Kind: update.SignatureJobCheck, FeedID: "news.daily", EpisodeID: "ep 1",
		State: update.SignatureJobDone, Total: 1, Completed: 1, CreatedAt: finished, FinishedAt: &finished,
		Results: []update.EpisodeSignatureResult{{EpisodeID: "ep 1", Title: "The morning briefing", Duration: 1800}},
	})
	if err != nil {
		return err
	}
	if err := store.SaveFinishedSignatureJob(ctx, mgmtstore.FinishedSignatureJob{ID: "job-fixture-1", FeedID: "news.daily", FinishedAt: finished, Payload: jobPayload}); err != nil {
		return err
	}

	rssOld := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<rss version=\"2.0\">\n<channel>\n<title>Morning News</title>\n<item><title>The morning briefing</title></item>\n</channel>\n</rss>\n"
	rssNew := strings.Replace(rssOld, "<title>The morning briefing</title>", "<title>Morning Briefing (RSS)</title>", 1)
	opmlOld := "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<opml version=\"2.0\">\n<head><title>Podsync</title></head>\n<body>\n<outline text=\"Morning News\" />\n</body>\n</opml>\n"
	opmlNew := strings.Replace(opmlOld, "Morning News", "Morning News and Talk Daily", 1)
	if err := snapshotPublication(ctx, store, "news.daily", "rss", "<rss>failed fixture publication</rss>\n", false); err != nil {
		return err
	}
	if err := snapshotPublication(ctx, store, "news.daily", "rss", rssOld, true); err != nil {
		return err
	}
	if err := snapshotPublication(ctx, store, "news.daily", "rss", rssNew, true); err != nil {
		return err
	}
	if err := snapshotPublication(ctx, store, "", "opml", opmlOld, true); err != nil {
		return err
	}
	if err := snapshotPublication(ctx, store, "", "opml", opmlNew, true); err != nil {
		return err
	}

	if _, err := store.SaveWebhookDestination(ctx, mgmtstore.WebhookDestination{Name: "Ops webhook", URLRef: "env:PODSYNC_SYNTHETIC_WEBHOOK", Enabled: false}); err != nil {
		return err
	}
	if _, err := store.SaveSignalRule(ctx, signal.Rule{Name: "Feed update failures", Types: []signal.Type{signal.UpdateFailed, signal.FeedRetired}, MinSeverity: signal.Warning, Enabled: true}); err != nil {
		return err
	}
	if _, err := store.SaveSignalRule(ctx, signal.Rule{Name: "Talk failures", Types: []signal.Type{signal.UpdateFailed}, FeedID: "talk", MinSeverity: signal.Warning, Enabled: true}); err != nil {
		return err
	}
	if _, err := store.EmitSignal(ctx, signal.UpdateFailed, "talk"); err != nil {
		return err
	}
	if _, err := store.EmitSignal(ctx, signal.UpdateFailed, "news.daily"); err != nil {
		return err
	}
	if _, err := store.EmitSignal(ctx, signal.UpdateSucceeded, "news.daily"); err != nil {
		return err
	}

	state, err := store.FeedLifecycle(ctx, "retired-show")
	if err != nil {
		return err
	}
	if _, err := store.SetFeedRetired(ctx, "retired-show", state.Revision, true); err != nil {
		return err
	}
	return nil
}

func snapshotPublication(ctx context.Context, store *mgmtstore.Store, feedID, kind, content string, published bool) error {
	id, err := store.BeginPublication(ctx, feedID, kind, content)
	if err != nil {
		return err
	}
	return store.FinishPublication(ctx, id, published)
}
