// Command podsync is Podsync's entry point: it loads the TOML configuration, then either runs one
// round of feed updates and exits (--headless), validates the configuration (--check-config),
// re-imports the configuration file into the management store (--reimport), or
// starts the long-running service — the scheduler, cron, the public web server (services/web), and
// optionally the authenticated admin interface (services/admin) — until it receives SIGINT/SIGTERM.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jessevdk/go-flags"
	"github.com/mxpv/podsync/internal/logbuf"
	"github.com/mxpv/podsync/pkg/audiobookshelf"
	"github.com/mxpv/podsync/pkg/audiosig"
	"github.com/mxpv/podsync/pkg/configschema"
	"github.com/mxpv/podsync/pkg/mgmtstore"
	"github.com/mxpv/podsync/pkg/netpolicy"
	"github.com/mxpv/podsync/pkg/operation"
	"github.com/mxpv/podsync/pkg/override"
	"github.com/mxpv/podsync/pkg/recovery"
	"github.com/mxpv/podsync/pkg/restoregate"
	"github.com/mxpv/podsync/pkg/session"
	"github.com/mxpv/podsync/pkg/webhook"
	"github.com/mxpv/podsync/services/admin"
	"github.com/mxpv/podsync/services/update"
	"github.com/mxpv/podsync/services/web"
	"github.com/robfig/cron/v3"
	log "github.com/sirupsen/logrus"
	"golang.org/x/sync/errgroup"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/mxpv/podsync/pkg/db"
	"github.com/mxpv/podsync/pkg/engine"
	"github.com/mxpv/podsync/pkg/fs"
	"github.com/mxpv/podsync/pkg/ytdl"
)

// Opts are Podsync's command-line flags, parsed with go-flags.
type Opts struct {
	Backup         bool   `long:"backup" description:"Create an encrypted management backup in the configured Recovery Vault, then exit"`
	RehearseBackup string `long:"rehearse-backup" description:"Rehearse this Recovery Vault backup ID in isolation; never applies a restore"`
	ConfigPath     string `long:"config" short:"c" default:"config.toml" env:"PODSYNC_CONFIG_PATH" description:"Path to the configuration file"`
	Headless       bool   `long:"headless" description:"Run one update of every feed, then exit (no web server)"`
	Debug          bool   `long:"debug" description:"Enable debug logging"`
	NoBanner       bool   `long:"no-banner" description:"Do not print the startup banner"`
	CheckConfig    bool   `long:"check-config" description:"Validate the configuration file and exit"`
	Init           bool   `long:"init" description:"Write a starter configuration file to the --config path and exit"`
	// NoConfigWatch disables reloading when the configuration file changes (SIGHUP still reloads).
	NoConfigWatch  bool   `long:"no-config-watch" env:"PODSYNC_NO_CONFIG_WATCH" description:"Do not reload the configuration when the file changes (SIGHUP still reloads)"`
	HashPassword   bool   `long:"hash-password" description:"Print a bcrypt hash for admin.password_hash and exit (reads the password from the terminal or stdin)"`
	Reimport       bool   `long:"reimport" description:"Print what re-importing the configuration file's feeds and global cleanup and downloader settings into the management store would add, change or remove, and exit"`
	MigrateStorage string `long:"migrate-storage" description:"Preview an offline local-to-S3 migration using the storage section of this destination configuration file"`
	Apply          bool   `long:"apply" description:"Apply --reimport additions and changes, or copy, verify and switch --migrate-storage (source files are retained)"`
}

const banner = `
 _______  _______  ______   _______           _        _______ 
(  ____ )(  ___  )(  __  \ (  ____ \|\     /|( (    /|(  ____ \
| (    )|| (   ) || (  \  )| (    \/( \   / )|  \  ( || (    \/
| (____)|| |   | || |   ) || (_____  \ (_) / |   \ | || |      
|  _____)| |   | || |   | |(_____  )  \   /  | (\ \) || |      
| (      | |   | || |   ) |      ) |   ) (   | | \   || |      
| )      | (___) || (__/  )/\____) |   | |   | )  \  || (____/\
|/       (_______)(______/ \_______)   \_/   |/    )_)(_______/
`

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
	arch    = ""
)

func main() {
	log.SetFormatter(&log.TextFormatter{
		TimestampFormat: time.RFC3339,
		FullTimestamp:   true,
	})
	// Recent log entries are kept in memory for the admin interface's Logs page.
	logs := logbuf.New(logbuf.DefaultCapacity)
	log.AddHook(logs)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Parse args
	opts := Opts{}
	_, err := flags.Parse(&opts)
	if err != nil {
		var flagsErr *flags.Error
		if errors.As(err, &flagsErr) && flagsErr.Type == flags.ErrHelp {
			return // help was printed
		}
		log.WithError(err).Fatal("failed to parse command line arguments")
	}

	if opts.Debug {
		log.SetLevel(log.DebugLevel)
	}

	if !opts.Init {
		opts.ConfigPath = resolveConfigPath(opts.ConfigPath)
	}

	if opts.HashPassword {
		if err := runHashPassword(os.Stdin, os.Stdout, os.Stderr); err != nil {
			exitWithError(err.Error())
		}
		return
	}

	if opts.Init {
		if err := writeStarterConfig(opts.ConfigPath); err != nil {
			exitWithError(fmt.Sprintf("failed to create starter configuration: %v", err))
		}
		fmt.Printf("Created starter configuration at %s\nAdd your feeds to it, then start Podsync.\n", absPath(opts.ConfigPath))
		return
	}

	if opts.CheckConfig {
		os.Exit(runCheckConfig(ctx, opts.ConfigPath))
	}

	if opts.Backup || opts.RehearseBackup != "" {
		if (opts.Backup && opts.RehearseBackup != "") || opts.Reimport || opts.MigrateStorage != "" || opts.Apply {
			exitWithError("recovery commands cannot be combined with each other, --apply or migration commands")
		}
		recoveryCtx, stopRecovery := context.WithCancel(ctx)
		go func() {
			select {
			case <-stop:
				stopRecovery()
			case <-recoveryCtx.Done():
			}
		}()
		code := runRecovery(recoveryCtx, opts.ConfigPath, opts.Backup, opts.RehearseBackup, os.Stdout)
		stopRecovery()
		os.Exit(code)
	}
	if opts.Reimport && opts.MigrateStorage != "" {
		exitWithError("--reimport and --migrate-storage cannot be combined")
	}
	if opts.Apply && !opts.Reimport && opts.MigrateStorage == "" {
		exitWithError("--apply is used with --reimport or --migrate-storage")
	}
	if opts.MigrateStorage != "" {
		migrationCtx, stopMigration := context.WithCancel(ctx)
		go func() {
			select {
			case <-stop:
				stopMigration()
			case <-migrationCtx.Done():
			}
		}()
		code := runStorageMigration(migrationCtx, opts.ConfigPath, opts.MigrateStorage, opts.Apply, os.Stdout)
		stopMigration()
		os.Exit(code)
	}
	if opts.Reimport {
		os.Exit(runReimport(ctx, opts.ConfigPath, opts.Apply, os.Stdout))
	}

	if !opts.NoBanner {
		log.Info(banner)
	}

	log.WithFields(log.Fields{
		"version": version,
		"commit":  commit,
		"date":    date,
		"arch":    arch,
	}).Info("running podsync")

	// Load TOML file
	log.Debugf("loading configuration %q", opts.ConfigPath)
	cfg, firstRunPassword, created, err := loadStartupConfig(opts.ConfigPath)
	if err != nil {
		exitWithError(err.Error())
	}
	if created && opts.Headless {
		log.Error("headless mode cannot complete first-run setup; run Podsync normally and sign in to the admin interface")
		os.Exit(2)
	}
	if cfg.Log.Filename != "" {
		log.Infof("Using log file: %s", cfg.Log.Filename)

		log.SetOutput(&lumberjack.Logger{
			Filename:   cfg.Log.Filename,
			MaxSize:    cfg.Log.MaxSize,
			MaxBackups: cfg.Log.MaxBackups,
			MaxAge:     cfg.Log.MaxAge,
			Compress:   cfg.Log.Compress,
		})

		// Optionally enable debug mode from config.toml
		if cfg.Log.Debug {
			log.SetLevel(log.DebugLevel)
		}
	}

	// Feeds, users and sessions live in the management database. It is opened on every start, so its
	// migrations run here. The first start imports the configuration file's feeds and global
	// settings into it; from then on the running configuration takes them from the store.
	management, err := openManagementStore(ctx, cfg.Database.ManagementFile)
	if err != nil {
		log.WithError(err).Fatal("failed to open the management database")
	}
	defer func() {
		if err := management.Close(); err != nil {
			log.WithError(err).Error("failed to close the management database")
		}
	}()
	source := newManagedConfig(opts.ConfigPath, management)
	if cfg, err = source.start(ctx); err != nil {
		log.WithError(err).Fatal("failed to load the configuration")
	}
	if !created {
		if warning := noFeedsWarning(cfg, opts.ConfigPath); warning != "" {
			log.Warn(warning)
		}
	}
	if err := ensureRecoveryAdmin(ctx, management, cfg.Admin); err != nil {
		log.WithError(err).Fatal("failed to create the recovery administrator")
	}

	if err := validateRuntimeDependencies(ctx, cfg); err != nil {
		log.WithError(err).Fatal("startup validation failed")
	}

	downloader, err := ytdl.New(ctx, cfg.Downloader)
	if err != nil {
		log.WithError(err).Fatal("youtube-dl error")
	}
	engineRoom, err := openEngineRoom(ctx, cfg, management, downloader)
	if err != nil {
		log.WithError(err).Fatal("failed to open the Engine Room")
	}

	database, err := db.NewBadger(&cfg.Database)
	if err != nil {
		log.WithError(err).Fatal("failed to open database")
	}
	defer func() {
		if err := database.Close(); err != nil {
			log.WithError(err).Error("failed to close database")
		}
	}()

	// OIDC sign-in contacts the provider only when someone signs in, so a provider that is down does
	// not stop startup. A broken secret reference does, since it would never work.
	oidcClient, err := newOIDCClient(cfg.OIDC)
	if err != nil {
		log.WithError(err).Fatal("failed to set up OIDC sign-in")
	}

	var storage fs.Storage
	switch cfg.Storage.Type {
	case "local":
		storage, err = fs.NewLocal(cfg.Storage.Local.DataDir, cfg.Server.WebUIEnabled)
	case "s3":
		storage, err = fs.NewS3(cfg.Storage.S3) // no WebUI page: the bucket, or Podsync in "podsync" mode, serves only feeds and episodes
	default:
		log.Fatalf("unknown storage type: %s", cfg.Storage.Type)
	}
	if err != nil {
		log.WithError(err).Fatal("failed to open storage")
	}
	if bucket, ok := storage.(*fs.S3); ok && bucket.ServedByPodsync() {
		go warnIfBucketIsPublic(ctx, bucket)
	}

	// Run updater thread
	log.Debug("creating key providers")
	keys, err := newKeyProviders(cfg.Tokens)
	if err != nil {
		log.WithError(err).Fatal("failed to create key providers")
	}

	// The restore gate pauses scheduled downloads/updates, hooks and webhook deliveries for the
	// whole restore or rehearsal window. It is shared by every runtime component.
	restoreGate := restoregate.New()

	log.Debug("creating update manager")
	manager, err := update.NewUpdater(cfg.Feeds, keys, cfg.Server.Hostname, cfg.Signatures.RootDir, downloader, database, storage)
	if err != nil {
		log.WithError(err).Fatal("failed to create updater")
	}
	manager.SetRestoreGate(restoreGate)
	manager.SetRumbleCookiesFile(cfg.Providers.Rumble.CookiesFile)
	manager.SetOverrides(management)
	manager.SetReviewStore(management)
	manager.SetHistoryStore(management)
	manager.SetFinishedJobStore(management)
	manager.SetEpisodePolicies(management)
	manager.SetPublicationSnapshots(management)
	manager.SetLifecycleReader(management)
	stoppedFeeds, err := management.StoppedFeedIDs(ctx)
	if err != nil {
		log.WithError(err).Fatal("failed to read retired feeds")
	}
	if err := management.PruneHistory(ctx); err != nil {
		log.WithError(err).Error("history retention failed at startup")
	}
	if err := management.PruneWebhookAttempts(ctx); err != nil {
		log.WithError(err).Error("webhook attempt retention failed at startup")
	}
	webhookClient, err := netpolicy.NewProbeClient(cfg.Server.Hostname, cfg.Outbound)
	if err != nil {
		log.WithError(err).Fatal("invalid outbound webhook policy")
	}
	opmlPublisher := update.NewOPMLPublisher(func(buildCtx context.Context) error {
		return manager.BuildOPMLNow(buildCtx)
	}, time.Second)
	manager.SetOPMLPublisher(opmlPublisher)
	if cfg.Audiobookshelf.Enabled {
		manager.SetAudiobookshelfExporter(audiobookshelf.NewExporter(cfg.Audiobookshelf.PodcastRoot))
		log.WithField("podcast_root", cfg.Audiobookshelf.PodcastRoot).Info("audiobookshelf hardlink export enabled")
	}

	// In Headless mode, do one round of feed updates and quit
	if opts.Headless {
		if _, err := engineRoom.Update(ctx); err != nil && !errors.Is(err, engine.ErrDisabled) {
			log.WithError(err).Error("downloader self-update failed")
		}
		started := time.Now()
		var summaries []*update.FeedSyncSummary
		for _, _feed := range cfg.Feeds {
			if stoppedFeeds[_feed.ID] {
				continue
			}
			summary, err := manager.UpdateWithSummary(ctx, _feed)
			emitUpdateSignal(ctx, management, _feed.ID, err)
			if summary != nil {
				summaries = append(summaries, summary)
			}
			if err != nil {
				log.WithError(err).Errorf("failed to update feed: %s", _feed.URL)
			}
		}
		if err := manager.FlushOPML(ctx); err != nil {
			log.WithError(err).Error("failed to flush opml publisher")
		}
		if err := (webhook.Worker{Store: management, Sender: webhookClient, Gate: restoreGate}).RunOnce(ctx); err != nil {
			log.WithError(err).Error("headless webhook delivery failed")
		}
		logGlobalSyncSummary(summaries, time.Since(started))
		return
	}

	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		(webhook.Worker{Store: management, Sender: webhookClient, Gate: restoreGate}).Run(ctx)
		return ctx.Err()
	})
	group.Go(func() error {
		engineRoom.Run(ctx) // returns at once while self-update is off
		return nil
	})
	group.Go(func() error {
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
				if err := management.PruneHistory(ctx); err != nil {
					log.WithError(err).Error("history retention failed")
				}
			}
		}
	})
	defer func() {
		if err := manager.FlushOPML(context.Background()); err != nil {
			log.WithError(err).Error("failed to flush opml publisher")
		}
		log.Info("gracefully stopped")
	}()

	scheduler := update.NewScheduler(notifyingUpdater{inner: manager, events: management}, 4, 64)
	scheduler.SetRestoreGate(restoreGate)
	for id := range stoppedFeeds {
		scheduler.Retire(id, nil)
	}
	scheduler.Start(ctx)
	defer scheduler.Stop()

	// Feeds are scheduled with cron. The same schedule is updated when the configuration is reloaded.
	// Nothing is queued until the admin interface is listening, below.
	c := cron.New(cron.WithChain(cron.SkipIfStillRunning(cron.DiscardLogger)))
	operations := operation.NewRegistry(nil)
	schedule := newFeedSchedule(c, scheduledUpdates{ops: operations, queue: scheduler, gate: restoreGate}, opts.NoBanner)
	schedule.SetRetirementReader(management)

	reloader := &configReloader{
		path:     opts.ConfigPath,
		source:   source,
		updater:  manager,
		schedule: schedule,
		current:  cfg,
		startup:  cfg,
		validate: func(next *Config) error { return validateRuntimeDependencies(ctx, next) },
		afterReload: func(feedChanges) {
			opmlPublisher.Request(ctx)
		},
	}
	retirement := &retirementController{store: management, scheduler: scheduler, schedule: schedule, reloader: reloader,
		afterPublicationChange: func(buildCtx context.Context, action mgmtstore.FeedAction, _ mgmtstore.FeedLifecycle) error {
			if action == mgmtstore.ActionUnpublish || action == mgmtstore.ActionRepublish || action == mgmtstore.ActionRestore {
				return manager.BuildOPMLNow(buildCtx)
			}
			return nil
		},
	}

	// Reload the configuration on SIGHUP, and when the file changes unless disabled.
	hangup := make(chan os.Signal, 1)
	signal.Notify(hangup, syscall.SIGHUP)
	group.Go(func() error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-hangup:
				_, _ = reloader.Reload("SIGHUP")
			}
		}
	})
	if !opts.NoConfigWatch {
		log.WithField("config", absPath(opts.ConfigPath)).Info("watching configuration file for changes; tokens and the Rumble cookies file reload automatically, and feed changes there need podsync --reimport")
		group.Go(func() error {
			watchConfigFile(ctx, opts.ConfigPath, configWatchInterval, func() {
				_, _ = reloader.Reload("file changed")
			})
			return ctx.Err()
		})
	}

	// Stop on SIGINT/SIGTERM.
	group.Go(func() error {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stop:
			cancel()
			return nil
		}
	})

	if cfg.Server.DebugEndpoints && !cfg.Admin.Enabled {
		log.Warn("server.debug_endpoints is on, but runtime metrics (/debug/vars) are served only by the admin interface, behind sign-in, and it is off. Enable [admin] to reach them.")
	}

	// The admin interface has its own listener, so it runs with local and S3 storage alike.
	if cfg.Admin.Enabled {
		probeClient := webhookClient
		schema := configschema.Generate(reflect.TypeOf(Config{}))
		limitHookSchema(schema, cfg.Hooks)
		validateRuntime := func(next *Config) error { return validateRuntimeDependencies(ctx, next) }
		var vault *recovery.Vault
		if cfg.Recovery.Directory != "" {
			vault, err = recovery.New(cfg.Recovery, management, manager.ArchiveInventory)
			if err != nil {
				log.WithError(err).Fatal("failed to initialize Recovery Vault")
			}
			if err := vault.RemoveAbandoned(); err != nil {
				log.WithError(err).Warn("could not remove files an interrupted backup or rehearsal left in the Recovery Vault")
			}
		}
		deletion := &feedDeletion{lifecycle: retirement, data: manager, ops: operations, reload: reloader.Reload}
		if vault != nil {
			deletion.vault = vault
		}
		verifyRestore := func(ctx context.Context, _ recovery.Rehearsal) error {
			return retirement.Verify(ctx)
		}
		adminServer, err := admin.New(admin.Options{
			Archive:        manager,
			Recovery:       recoveryVaultOption(vault, management, reloader.Reload, retirement.Reconcile, restoreGate, verifyRestore),
			StoreReplacing: management.Replacing,
			RestoreActive:  restoreGate.Active,
			Engine:         engineRoom,
			WorkContext:    ctx,
			Config:         cfg.Admin,
			Runtime:        overrideRuntime{Runtime: adminRuntime{reloader: reloader, schedule: schedule, queue: scheduler, gate: restoreGate, sessions: manager, hostname: cfg.Server.Hostname}, reader: management},
			DB:             override.ReadStorage{Storage: database, Overrides: management},
			Version:        version,
			ConfigPath:     absPath(opts.ConfigPath),
			Schema:         schema,
			Store:          newConfigEditorStore(source, schema, reloader, validateRuntime),
			Files:          configFiles{reloader: reloader, probe: probeAudioFile},
			Setup:          created,
			Signatures:     manager,
			Logs:           logs,
			Sessions:       session.NewManager(management, session.AudienceAdmin),
			Users:          admin.StoreUsers{Store: management},
			OIDC:           oidcClient,
			Groups:         cfg.Access.Mapping(),
			// Runtime metrics are diagnostics, so they are served here, behind admin sign-in.
			DebugEndpoints:       cfg.Server.DebugEndpoints,
			Operations:           operations,
			Reviews:              management,
			HistoryRetention:     management,
			History:              management,
			MetadataPublisher:    manager,
			Profiles:             management,
			Signals:              management,
			Webhooks:             management,
			Retirement:           retirement,
			Deletion:             deletion,
			Ledger:               manager,
			Publications:         management,
			PublicationRebuilder: manager,
			PublicationProber:    probeClient,
		})
		if err != nil {
			log.WithError(err).Fatal("failed to create admin interface")
		}
		adminListener, err := net.Listen("tcp", adminServer.Addr)
		if err != nil {
			log.WithError(err).Fatal("failed to start admin listener")
		}
		group.Go(func() error {
			log.WithFields(log.Fields{"address": adminServer.Addr, "auth": cfg.Admin.Auth}).Info("running admin interface")
			return adminServer.Serve(adminListener)
		})
		group.Go(func() error {
			<-ctx.Done()
			ctxShutDown, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelShutdown()
			if err := adminServer.Shutdown(ctxShutDown); err != nil {
				log.WithError(err).Error("admin interface shutdown failed")
			}
			return ctx.Err()
		})
	}
	if created {
		printFirstRunInstructions(os.Stdout, absPath(opts.ConfigPath), cfg.Admin, firstRunPassword)
	}

	// Start scheduling only now that the admin interface is up, so a long queue of initial updates
	// cannot delay it. Reconcile schedules the feeds and checks each one's gate and cron entry
	// against its stored lifecycle state, which is authoritative after a crash.
	if err := retirement.Reconcile(ctx); err != nil {
		log.WithError(err).Fatal("can't schedule feeds")
	}
	c.Start()
	group.Go(func() error {
		<-ctx.Done()
		log.Info("shutting down cron")
		c.Stop()
		return ctx.Err()
	})

	var webListener net.Listener
	if !cfg.webServerRuns() {
		// In S3 "bucket" mode the bucket serves itself, so there is no web server; keep scheduling.
		log.Info(`using S3 storage with serve = "bucket"; the bucket serves feeds and episodes, so the web server is disabled`)
	} else {
		srv := web.New(cfg.Server, storage, database)
		srv.SetFeedCount(reloader.FeedCount)
		srv.SetLifecycleReader(management)
		webListener, err = net.Listen("tcp", srv.Addr)
		if err != nil {
			log.WithError(err).Fatal("failed to start web listener")
		}

		group.Go(func() error {
			log.Infof("running listener at %s", srv.Addr)
			if cfg.Server.TLS {
				return srv.ServeTLS(webListener, cfg.Server.CertificatePath, cfg.Server.KeyFilePath)
			}
			return srv.Serve(webListener)
		})
		group.Go(func() error {
			<-ctx.Done()
			ctxShutDown, cancelShutdown := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancelShutdown()
			log.Info("shutting down web server")
			if err := srv.Shutdown(ctxShutDown); err != nil {
				log.WithError(err).Error("server shutdown failed")
			}
			return ctx.Err()
		})
	}

	if err := group.Wait(); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, http.ErrServerClosed) {
		log.WithError(err).Error("wait error")
	}
}

// configWatchInterval is how often the configuration file is checked for changes.
const configWatchInterval = 5 * time.Second

func logGlobalSyncSummary(summaries []*update.FeedSyncSummary, duration time.Duration) {
	fields := log.Fields{"feeds_processed": len(summaries), "duration": duration}
	for _, summary := range summaries {
		if summary == nil {
			continue
		}
		fields["source_items_found"] = fieldsInt(fields, "source_items_found") + summary.SourceItemsFound
		fields["new_items_discovered"] = fieldsInt(fields, "new_items_discovered") + summary.NewItemsDiscovered
		fields["downloaded"] = fieldsInt(fields, "downloaded") + summary.Downloaded
		fields["reused_existing_media"] = fieldsInt(fields, "reused_existing_media") + summary.ReusedExistingMedia
		fields["skipped"] = fieldsInt(fields, "skipped") + summary.Skipped
		fields["excluded"] = fieldsInt(fields, "excluded") + summary.Excluded
		fields["failed"] = fieldsInt(fields, "failed") + summary.Failed
	}
	log.WithFields(fields).Info("Podsync sync completed")
}

func fieldsInt(fields log.Fields, key string) int {
	if value, ok := fields[key].(int); ok {
		return value
	}
	return 0
}

// loadStartupConfig loads the configuration for a normal run. When the file does not exist, it
// writes a starter configuration (if the directory exists) and loads that instead.
func loadStartupConfig(path string) (*Config, string, bool, error) {
	cfg, err := LoadConfig(path)
	if err == nil || !errors.Is(err, ErrConfigNotFound) {
		if err != nil {
			return nil, "", false, fmt.Errorf("failed to load configuration: %w", err)
		}
		return cfg, "", false, nil
	}
	temporaryPassword, writeErr := writeFirstRunConfig(path)
	if writeErr != nil {
		return nil, "", false, fmt.Errorf("%s\n\nA configuration could not be created automatically: %v", missingConfigHelp(absPath(path)), writeErr)
	}
	cfg, err = LoadConfig(path)
	if err != nil {
		return nil, "", false, fmt.Errorf("failed to load the generated configuration: %w", err)
	}
	return cfg, temporaryPassword, true, nil
}

// printFirstRunInstructions tells the user how to sign in after a first launch. It goes to stdout
// rather than the log so the temporary password is never written to a configured log file.
func printFirstRunInstructions(w io.Writer, path string, adminCfg admin.Config, password string) {
	fmt.Fprintf(w, `
Podsync created a minimal configuration at %s.
Finish setting up Podsync in the admin interface:

  Address:             %s
  Username:            %s
  Temporary password:  %s

This password is shown only once. Sign in to add your first feed and choose your own password
on the Setup tab; the new password takes effect after a restart.

`, path, adminURL(adminCfg), adminCfg.Username, password)
}

// adminURL is the address to open for the admin interface configured by cfg.
func adminURL(cfg admin.Config) string {
	host := strings.TrimSpace(cfg.BindAddress)
	if host == "" || host == "*" || host == "0.0.0.0" || host == "::" {
		host = "localhost"
	}
	return fmt.Sprintf("http://%s/", net.JoinHostPort(host, strconv.Itoa(cfg.Port)))
}

// runCheckConfig validates the configuration and runtime dependencies without starting Podsync.
// It returns the process exit code.
func runCheckConfig(ctx context.Context, path string) int {
	cfg, err := LoadConfig(path)
	if err != nil {
		if errors.Is(err, ErrConfigNotFound) {
			fmt.Fprintln(os.Stderr, missingConfigHelp(absPath(path)))
		} else {
			fmt.Fprintf(os.Stderr, "Configuration is invalid: %v\n", err)
		}
		return 1
	}
	if err := validateRuntimeDependencies(ctx, cfg); err != nil {
		fmt.Fprintf(os.Stderr, "Configuration is valid, but a runtime dependency is missing: %v\n", err)
		return 1
	}
	fmt.Printf("Configuration OK: %s (%d feeds)\n", absPath(path), len(cfg.Feeds))
	return 0
}

// exitWithError prints a (possibly multi-line) message to stderr and exits. Unlike log.Fatal,
// it keeps line breaks readable.
func exitWithError(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(1)
}

func validateRuntimeDependencies(ctx context.Context, cfg *Config) error {
	if cfg == nil {
		return nil
	}
	if requiresSignatureTooling(cfg) {
		if err := audiosig.EnsureFFmpegAvailable(ctx); err != nil {
			return err
		}
		if _, err := exec.LookPath("ffprobe"); err != nil {
			return fmt.Errorf("ffprobe not found in PATH")
		}
	}
	return nil
}

func requiresSignatureTooling(cfg *Config) bool {
	if cfg == nil {
		return false
	}
	if strings.TrimSpace(cfg.Signatures.RootDir) != "" || strings.TrimSpace(os.Getenv("PODSYNC_SIGNATURES_DIR")) != "" {
		return true
	}
	sigRoot := cfg.signaturesRoot()
	for id, feedCfg := range cfg.Feeds {
		if feedCfg == nil {
			continue
		}
		if feedCfg.Custom.SponsorBlockConfig().Enabled || len(feedCfg.SignatureRules) > 0 {
			return true
		}
		// Signature trimming is active for any feed with a rules.json, including under the
		// default location in the local data directory.
		if sigRoot != "" {
			if _, err := os.Stat(update.SignatureRulesPath(sigRoot, id)); err == nil {
				return true
			}
		}
	}
	return false
}
