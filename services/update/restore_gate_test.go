package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/feed"
	"github.com/mxpv/podsync/pkg/model"
	"github.com/mxpv/podsync/pkg/restoregate"
)

func TestRestoreGateSkipsHooksAndDownloads(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hook helper uses sh")
	}
	gate := restoregate.New()
	marker := filepath.Join(t.TempDir(), "hook-ran")
	hook := &feed.ExecHook{Command: []string{"sh", "-c", `touch "$1"`, "sh", marker}}
	feedConfig := &feed.Config{ID: "show", PostEpisodeDownload: []*feed.ExecHook{hook}}
	episode := &model.Episode{ID: "ep"}
	logger := log.New()

	manager := &Manager{restoreGate: gate}
	gate.Enter()
	manager.runHooks(context.Background(), feedConfig, episode, "post_episode_download", feedConfig.PostEpisodeDownload, nil, logger)
	_, err := os.Stat(marker)
	assert.True(t, os.IsNotExist(err), "a hook must not run while a restore gate is held")

	gate.Leave()
	manager.runHooks(context.Background(), feedConfig, episode, "post_episode_download", feedConfig.PostEpisodeDownload, nil, logger)
	_, err = os.Stat(marker)
	require.NoError(t, err, "the same hook runs once the gate releases")
}

func TestRestoreGateStopsDownloadsAndSignatureJobs(t *testing.T) {
	ctx := context.Background()
	f := newRecoveryFixture(t)
	gate := restoregate.New()
	f.manager.SetRestoreGate(gate)
	gate.Enter()

	_, err := f.manager.UpdateWithSummary(ctx, f.config)
	require.ErrorIs(t, err, ErrRestorePaused)
	assert.Empty(t, f.downloader.called)

	episode, err := f.manager.db.GetEpisode(ctx, "show", "broken")
	require.NoError(t, err)
	_, err = f.manager.downloadEpisodes(ctx, f.config, []*model.Episode{episode})
	require.ErrorIs(t, err, ErrRestorePaused)
	assert.Empty(t, f.downloader.called)

	_, err = f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show"})
	require.True(t, errors.Is(err, ErrRestorePaused))

	gate.Leave()
	_, jobErr := f.manager.StartSignatureJob(SignatureJobRequest{Kind: SignatureJobScan, FeedID: "show"})
	assert.False(t, errors.Is(jobErr, ErrRestorePaused), "the restore gate no longer refuses new jobs after it releases")
}
