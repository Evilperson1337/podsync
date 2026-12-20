package main

import (
	"context"
	"path/filepath"

	"github.com/mxpv/podsync/pkg/engine"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/ytdl"
)

// engineDir is where the Engine Room keeps downloaded binaries: beside the management database,
// so it follows the deployment's data directory without a setting of its own.
func engineDir(cfg *Config) string {
	return filepath.Join(filepath.Dir(cfg.Database.ManagementFile), "engines")
}

// openEngineRoom opens the Engine Room and points the downloader at the binary it keeps active.
// Self-update follows downloader.self_update, a management setting that is off unless an
// administrator sets it.
func openEngineRoom(ctx context.Context, cfg *Config, store *mgmtstore.Store, downloader *ytdl.YoutubeDl) (*engine.Room, error) {
	return engine.Open(ctx, engine.Options{
		Store:      store,
		Dir:        engineDir(cfg),
		System:     downloader.Binary(),
		Custom:     cfg.Downloader.CustomBinary != "",
		SelfUpdate: cfg.Downloader.SelfUpdate,
		Source:     engine.DefaultSource(),
		Use:        downloader.UseBinary,
	})
}
