package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mxpv/podsync/services/web"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/model"
)

func TestLoadConfig(t *testing.T) {
	const file = `
[tokens]
youtube = "123"
vimeo = ["321", "456"]

[server]
port = 80
data_dir = "test/data/"

[database]
dir = "/home/user/db/"

[downloader]
self_update = true
timeout = 15

[feeds]
  [feeds.XYZ]
  url = "https://youtube.com/watch?v=ygIUF678y40"
  page_size = 48
  update_period = "5h"
  format = "audio"
  quality = "low"
	# duration filters are in seconds
	# max_age is in days
	# min_age is in days
  filters = { title = "regex for title here", min_duration = 0, max_duration = 86400, max_age = 365, min_age = 1}
  playlist_sort = "desc"
  clean = { keep_last = 10 }
  [feeds.XYZ.custom]
  cover_art = "http://img"
  cover_art_quality = "high"
  category = "TV"
  subcategories = ["1", "2"]
  explicit = true
  lang = "en"
  author = "Mrs. Smith (mrs@smith.org)"
  ownerName = "Mrs. Smith"
  ownerEmail = "mrs@smith.org"
  rss_metadata_url = "https://example.com/metadata.xml"

  sponsorBlockEnabled = true
  sponsorBlockCategories = ["sponsor", "intro"]
  `
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	assert.NoError(t, err)
	require.NotNil(t, config)

	assert.Equal(t, "test/data/", config.Server.DataDir)
	assert.EqualValues(t, 80, config.Server.Port)

	assert.Equal(t, "/home/user/db/", config.Database.Dir)

	require.Len(t, config.Tokens["youtube"], 1)
	assert.Equal(t, "123", config.Tokens["youtube"][0])
	require.Len(t, config.Tokens["vimeo"], 2)
	assert.Equal(t, "321", config.Tokens["vimeo"][0])
	assert.Equal(t, "456", config.Tokens["vimeo"][1])

	assert.Len(t, config.Feeds, 1)
	feed, ok := config.Feeds["XYZ"]
	assert.True(t, ok)
	assert.Equal(t, "https://youtube.com/watch?v=ygIUF678y40", feed.URL)
	assert.EqualValues(t, 48, feed.PageSize)
	assert.EqualValues(t, 5*time.Hour, feed.UpdatePeriod)
	assert.EqualValues(t, "audio", feed.Format)
	assert.EqualValues(t, "low", feed.Quality)
	assert.EqualValues(t, "regex for title here", feed.Filters.Title)
	assert.EqualValues(t, 0, feed.Filters.MinDuration)
	assert.EqualValues(t, 86400, feed.Filters.MaxDuration)
	assert.EqualValues(t, 365, feed.Filters.MaxAge)
	assert.EqualValues(t, 1, feed.Filters.MinAge)
	require.NotNil(t, feed.Clean)
	assert.EqualValues(t, 10, feed.Clean.KeepLast)
	assert.EqualValues(t, model.SortingDesc, feed.PlaylistSort)

	assert.EqualValues(t, "http://img", feed.Custom.CoverArt)
	assert.EqualValues(t, "high", feed.Custom.CoverArtQuality)
	assert.EqualValues(t, "TV", feed.Custom.Category)
	assert.True(t, feed.Custom.Explicit)
	assert.EqualValues(t, "en", feed.Custom.Language)
	assert.EqualValues(t, "Mrs. Smith (mrs@smith.org)", feed.Custom.Author)
	assert.EqualValues(t, "Mrs. Smith", feed.Custom.OwnerName)
	assert.EqualValues(t, "mrs@smith.org", feed.Custom.OwnerEmail)
	assert.EqualValues(t, "https://example.com/metadata.xml", feed.Custom.RSSMetadataURL)
	assert.True(t, feed.Custom.SponsorBlockConfig().Enabled)
	assert.EqualValues(t, []string{"sponsor", "intro"}, feed.Custom.SponsorBlockConfig().Categories)

	assert.EqualValues(t, feed.Custom.Subcategories, []string{"1", "2"})

	assert.Nil(t, config.Database.Badger)

	assert.True(t, config.Downloader.SelfUpdate)
	assert.EqualValues(t, 15, config.Downloader.Timeout)
}

func TestLoadEmptyKeyList(t *testing.T) {
	const file = `
[tokens]
vimeo = []

[server]
data_dir = "/data"
[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	assert.NoError(t, err)
	require.NotNil(t, config)

	require.Len(t, config.Tokens, 1)
	require.Len(t, config.Tokens["vimeo"], 0)
}

func TestApplyDefaults(t *testing.T) {
	const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	assert.NoError(t, err)
	assert.NotNil(t, config)

	assert.Len(t, config.Feeds, 1)
	feed, ok := config.Feeds["A"]
	require.True(t, ok)

	assert.EqualValues(t, feed.UpdatePeriod, model.DefaultUpdatePeriod)
	assert.EqualValues(t, feed.PageSize, 50)
	assert.EqualValues(t, feed.Quality, "high")
	assert.EqualValues(t, feed.Custom.CoverArtQuality, "high")
	assert.EqualValues(t, feed.Format, "video")
}

func TestLoadConfig_EmptyRSSMetadataURLIsIgnored(t *testing.T) {
	const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://rumble.com/c/example/livestreams"
  [feeds.A.custom]
  rss_metadata_url = ""
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	require.NoError(t, err)
	require.NotNil(t, config)
	assert.Equal(t, "", config.Feeds["A"].Custom.RSSMetadataURL)
}

func TestLoadConfig_InvalidSponsorBlockCategory(t *testing.T) {
	const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://rumble.com/c/example/livestreams"
  [feeds.A.custom]
  sponsorBlockEnabled = true
  sponsorBlockCategories = ["not-real"]
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	if err == nil {
		t.Fatalf("expected error, got config: %+v", config)
	}
}

func TestHttpServerListenAddress(t *testing.T) {
	const file = `
[server]
bind_address = "172.20.10.2"
port = 8080
path = "test"
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"

[database]
  badger = { truncate = true, file_io = true }
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	assert.NoError(t, err)
	require.NotNil(t, config)
	require.NotNil(t, config.Server.BindAddress)
	require.NotNil(t, config.Server.Path)
}

func TestDefaultHostname(t *testing.T) {
	cfg := Config{
		Server: web.Config{},
	}

	t.Run("empty hostname", func(t *testing.T) {
		cfg.applyDefaults("")
		assert.Equal(t, "http://localhost", cfg.Server.Hostname)
	})

	t.Run("empty hostname with port", func(t *testing.T) {
		cfg.Server.Hostname = ""
		cfg.Server.Port = 7979
		cfg.applyDefaults("")
		assert.Equal(t, "http://localhost:7979", cfg.Server.Hostname)
	})

	t.Run("skip overwrite", func(t *testing.T) {
		cfg.Server.Hostname = "https://my.host:4443"
		cfg.Server.Port = 80
		cfg.applyDefaults("")
		assert.Equal(t, "https://my.host:4443", cfg.Server.Hostname)
	})
}

func TestDefaultDatabasePath(t *testing.T) {
	cfg := Config{}
	cfg.applyDefaults("/home/user/podsync/config.toml")
	assert.Equal(t, filepath.Clean("/home/user/podsync/db"), filepath.Clean(cfg.Database.Dir))
}

func TestLoadBadgerConfig(t *testing.T) {
	const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"

[database]
  badger = { truncate = true, file_io = true }
`
	path := setup(t, file)
	defer os.Remove(path)

	config, err := LoadConfig(path)
	assert.NoError(t, err)
	require.NotNil(t, config)
	require.NotNil(t, config.Database.Badger)

	assert.True(t, config.Database.Badger.Truncate)
	assert.True(t, config.Database.Badger.FileIO)
}

func TestGlobalCleanupPolicy(t *testing.T) {
	t.Run("global cleanup policy applied to feeds without cleanup", func(t *testing.T) {
		const file = `
[cleanup]
keep_last = 25

[server]
data_dir = "/data"

[feeds]
  [feeds.FEED1]
  url = "https://youtube.com/channel/test1"
  
  [feeds.FEED2]
  url = "https://youtube.com/channel/test2"
  clean = { keep_last = 5 }
`
		path := setup(t, file)
		defer os.Remove(path)

		config, err := LoadConfig(path)
		assert.NoError(t, err)
		require.NotNil(t, config)

		// Global cleanup policy should be set
		require.NotNil(t, config.Cleanup)
		assert.EqualValues(t, 25, config.Cleanup.KeepLast)

		// FEED1 should inherit global cleanup policy
		feed1, ok := config.Feeds["FEED1"]
		assert.True(t, ok)
		require.NotNil(t, feed1.Clean)
		assert.EqualValues(t, 25, feed1.Clean.KeepLast)

		// FEED2 should keep its own cleanup policy
		feed2, ok := config.Feeds["FEED2"]
		assert.True(t, ok)
		require.NotNil(t, feed2.Clean)
		assert.EqualValues(t, 5, feed2.Clean.KeepLast)
	})

	t.Run("no global cleanup policy", func(t *testing.T) {
		const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.FEED1]
  url = "https://youtube.com/channel/test1"
  
  [feeds.FEED2]
  url = "https://youtube.com/channel/test2"
  clean = { keep_last = 5 }
`
		path := setup(t, file)
		defer os.Remove(path)

		config, err := LoadConfig(path)
		assert.NoError(t, err)
		require.NotNil(t, config)

		// Global cleanup policy should not be set
		assert.Nil(t, config.Cleanup)

		// FEED1 should have no cleanup policy
		feed1, ok := config.Feeds["FEED1"]
		assert.True(t, ok)
		assert.Nil(t, feed1.Clean)

		// FEED2 should keep its own cleanup policy
		feed2, ok := config.Feeds["FEED2"]
		assert.True(t, ok)
		require.NotNil(t, feed2.Clean)
		assert.EqualValues(t, 5, feed2.Clean.KeepLast)
	})

	t.Run("feed cleanup overrides global cleanup", func(t *testing.T) {
		const file = `
[cleanup]
keep_last = 100

[server]
data_dir = "/data"

[feeds]
  [feeds.FEED1]
  url = "https://youtube.com/channel/test1"
  clean = { keep_last = 10 }
`
		path := setup(t, file)
		defer os.Remove(path)

		config, err := LoadConfig(path)
		assert.NoError(t, err)
		require.NotNil(t, config)

		// Global cleanup policy should be set
		require.NotNil(t, config.Cleanup)
		assert.EqualValues(t, 100, config.Cleanup.KeepLast)

		// FEED1 should use its own cleanup policy, not the global one
		feed1, ok := config.Feeds["FEED1"]
		assert.True(t, ok)
		require.NotNil(t, feed1.Clean)
		assert.EqualValues(t, 10, feed1.Clean.KeepLast)
	})
}

func TestEnvironmentVariables(t *testing.T) {
	t.Run("environment variables override config tokens", func(t *testing.T) {
		const file = `
[tokens]
youtube = "original_key"
vimeo = "original_vimeo_key"

[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"
`
		path := setup(t, file)
		defer os.Remove(path)

		// Set environment variables
		t.Setenv("PODSYNC_YOUTUBE_API_KEY", "env_youtube_key")
		t.Setenv("PODSYNC_VIMEO_API_KEY", "env_vimeo_key")

		config, err := LoadConfig(path)
		assert.NoError(t, err)
		require.NotNil(t, config)

		// Environment variables should override config values
		require.Len(t, config.Tokens[model.ProviderYoutube], 1)
		assert.Equal(t, "env_youtube_key", config.Tokens[model.ProviderYoutube][0])

		require.Len(t, config.Tokens[model.ProviderVimeo], 1)
		assert.Equal(t, "env_vimeo_key", config.Tokens[model.ProviderVimeo][0])
	})

	t.Run("environment variables support multiple keys", func(t *testing.T) {
		const file = `
[server]
data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40"
`
		path := setup(t, file)
		defer os.Remove(path)

		// Set environment variable with multiple keys
		t.Setenv("PODSYNC_YOUTUBE_API_KEY", "key1 key2 key3")

		config, err := LoadConfig(path)
		assert.NoError(t, err)
		require.NotNil(t, config)

		// Should parse multiple keys from environment variable
		assert.ElementsMatch(t, []string{"key1", "key2", "key3"}, config.Tokens[model.ProviderYoutube])
	})
}

func TestLoadConfig_ValidatesFeedIDsAndExtensions(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.toml")
	for _, id := range []string{"../escape", "a/b", `a\b`, ".", "..", ".hidden", ""} {
		content := fmt.Sprintf("[feeds.%q]\nurl = \"https://example.com/x\"\n", id)
		_, err := loadConfigData(configPath, []byte(content))
		require.Error(t, err, "feed ID %q must be rejected", id)
		assert.Contains(t, err.Error(), "feed ID", "feed ID %q", id)
	}
	for _, id := range []string{"news.daily", "my show", "any_feed-ID"} {
		content := fmt.Sprintf("[feeds.%q]\nurl = \"https://example.com/x\"\n", id)
		_, err := loadConfigData(configPath, []byte(content))
		require.NoError(t, err, "feed ID %q must be accepted", id)
	}

	t.Run("unsafe custom extension", func(t *testing.T) {
		for _, extension := range []string{"../m4a", "m4a/../../x", `m4a\x`, "m 4a", ".m4a"} {
			content := fmt.Sprintf(`
[feeds.show]
url = "https://example.com/x"
format = "custom"
custom_format = { youtube_dl_format = "bestaudio", extension = %q }
`, extension)
			_, err := loadConfigData(configPath, []byte(content))
			require.Error(t, err, extension)
			assert.Contains(t, err.Error(), "custom_format.extension", extension)
		}
		content := `
[feeds.show]
url = "https://example.com/x"
format = "custom"
custom_format = { youtube_dl_format = "bestaudio", extension = "m4a" }
`
		_, err := loadConfigData(configPath, []byte(content))
		require.NoError(t, err)
	})
}

func TestLoadConfig_ValidatesCustomFormatHooksAndS3Hostname(t *testing.T) {
	t.Run("custom format requires extension and youtube-dl format", func(t *testing.T) {
		const file = `
[server]
hostname = "https://podsync.example.com"

[storage]
type = "local"
  [storage.local]
  data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  format = "custom"
`
		path := setup(t, file)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "custom_format.extension")
		assert.Contains(t, err.Error(), "custom_format.youtube_dl_format")
	})

	t.Run("hook validation rejects empty command and unsupported shell", func(t *testing.T) {
		const file = `
[server]
hostname = "https://podsync.example.com"

[storage]
type = "local"
  [storage.local]
  data_dir = "/data"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  [[feeds.A.post_episode_download]]
  command = []
  [[feeds.A.on_episode_download_error]]
  command = ["echo test"]
  shell = "nope"
`
		path := setup(t, file)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "post_episode_download")
		assert.Contains(t, err.Error(), "unsupported shell")
	})

	t.Run("s3 requires external hostname", func(t *testing.T) {
		const file = `
[server]
hostname = "http://localhost:8080"

[storage]
type = "s3"
  [storage.s3]
  endpoint_url = "https://s3.example.com"
  region = "us-east-1"
  bucket = "podsync"

[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
`
		path := setup(t, file)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "externally reachable")
	})
}

func TestLoadConfig_Audiobookshelf(t *testing.T) {
	const localStorage = `
[storage]
type = "local"
  [storage.local]
  data_dir = "/data/podsync"
`

	t.Run("disabled by default", func(t *testing.T) {
		path := setup(t, localStorage+`
[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
`)
		defer os.Remove(path)

		config, err := LoadConfig(path)
		require.NoError(t, err)
		assert.False(t, config.Audiobookshelf.Enabled)
		assert.Empty(t, config.Audiobookshelf.PodcastRoot)
		assert.False(t, config.Feeds["doctrine"].Audiobookshelf.Enabled)
		assert.Empty(t, config.Feeds["doctrine"].Audiobookshelf.Directory)
	})

	t.Run("valid global and feed config parses", func(t *testing.T) {
		path := setup(t, localStorage+`
[audiobookshelf]
enabled = true
podcast_root = "/data/media/podcasts"

[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  [feeds.doctrine.audiobookshelf]
  enabled = true
  directory = "Doctrine"
`)
		defer os.Remove(path)

		config, err := LoadConfig(path)
		require.NoError(t, err)
		assert.True(t, config.Audiobookshelf.Enabled)
		assert.Equal(t, "/data/media/podcasts", config.Audiobookshelf.PodcastRoot)
		assert.True(t, config.Feeds["doctrine"].Audiobookshelf.Enabled)
		assert.Equal(t, "Doctrine", config.Feeds["doctrine"].Audiobookshelf.Directory)
	})

	t.Run("missing podcast_root fails", func(t *testing.T) {
		path := setup(t, localStorage+`
[audiobookshelf]
enabled = true

[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
`)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "audiobookshelf.podcast_root is required")
	})

	t.Run("missing feed directory fails", func(t *testing.T) {
		path := setup(t, localStorage+`
[audiobookshelf]
enabled = true
podcast_root = "/data/media/podcasts"

[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  [feeds.doctrine.audiobookshelf]
  enabled = true
`)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `invalid audiobookshelf.directory for "doctrine"`)
	})

	for name, dir := range map[string]string{"traversal": "../escape", "absolute": "/data/media/podcasts/Doctrine"} {
		t.Run(name+" feed directory fails", func(t *testing.T) {
			path := setup(t, localStorage+`
[audiobookshelf]
enabled = true
podcast_root = "/data/media/podcasts"

[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  [feeds.doctrine.audiobookshelf]
  enabled = true
  directory = "`+dir+`"
`)
			defer os.Remove(path)

			_, err := LoadConfig(path)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "audiobookshelf.directory")
		})
	}

	t.Run("s3 storage is rejected", func(t *testing.T) {
		path := setup(t, `
[server]
hostname = "https://podsync.example.com"

[storage]
type = "s3"
  [storage.s3]
  endpoint_url = "https://s3.example.com"
  region = "us-east-1"
  bucket = "podsync"

[audiobookshelf]
enabled = true
podcast_root = "/data/media/podcasts"

[feeds]
  [feeds.doctrine]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
`)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "audiobookshelf export requires local storage")
	})
}

func setup(t *testing.T, file string) string {
	t.Helper()

	f, err := os.CreateTemp("", "")
	require.NoError(t, err)

	defer f.Close()

	_, err = f.WriteString(file)
	require.NoError(t, err)

	return f.Name()
}

func TestLoadConfig_SignatureRules(t *testing.T) {
	t.Setenv("PODSYNC_SIGNATURES_DIR", "")

	// newDataDir creates a local data dir holding feed "show"'s signature file.
	newDataDir := func(t *testing.T) string {
		dataDir := t.TempDir()
		sigDir := filepath.Join(dataDir, "show", "signatures")
		require.NoError(t, os.MkdirAll(sigDir, 0755))
		require.NoError(t, os.WriteFile(filepath.Join(sigDir, "intro.wav"), []byte("RIFF"), 0644))
		return dataDir
	}
	configFor := func(dataDir string, rules string) string {
		return `
[storage]
type = "local"
  [storage.local]
  data_dir = "` + filepath.ToSlash(dataDir) + `"

[feeds]
  [feeds.show]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
` + rules
	}

	t.Run("valid rules parse", func(t *testing.T) {
		path := setup(t, configFor(newDataDir(t), `
  [[feeds.show.signature_rules]]
  file = "intro.wav"
  action = "cut_before"
  pre = 0
  post = 1.5

  [[feeds.show.signature_rules]]
  file = "intro.wav"
  action = "remove_segment"
  post = 60
  max_matches = 10
  min_score = 0.75
  min_peak_ratio = 2
`))
		defer os.Remove(path)

		config, err := LoadConfig(path)
		require.NoError(t, err)
		rules := config.Feeds["show"].SignatureRules
		require.Len(t, rules, 2)
		assert.Equal(t, "cut_before", rules[0].Action)
		assert.EqualValues(t, 1.5, rules[0].PostSeconds)
		assert.Equal(t, 10, rules[1].MaxMatches)
		assert.EqualValues(t, 60, rules[1].PostSeconds, "integer values are accepted for decimal fields")
		assert.EqualValues(t, 0.75, rules[1].MinScore)
		assert.EqualValues(t, 2, rules[1].MinPeakRatio)
	})

	t.Run("invalid action fails", func(t *testing.T) {
		path := setup(t, configFor(newDataDir(t), `
  [[feeds.show.signature_rules]]
  file = "intro.wav"
  action = "cut_befor"
`))
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), `signature_rules[0] for "show"`)
		assert.Contains(t, err.Error(), `"cut_befor"`)
	})

	t.Run("missing signature file fails", func(t *testing.T) {
		path := setup(t, configFor(newDataDir(t), `
  [[feeds.show.signature_rules]]
  file = "intro.wv"
  action = "cut_before"
`))
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "intro.wv")
	})

	t.Run("relative file with s3 and no root fails", func(t *testing.T) {
		path := setup(t, `
[server]
hostname = "https://podsync.example.com"

[storage]
type = "s3"
  [storage.s3]
  endpoint_url = "https://s3.example.com"
  region = "us-east-1"
  bucket = "podsync"

[feeds]
  [feeds.show]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  [[feeds.show.signature_rules]]
  file = "intro.wav"
  action = "cut_before"
`)
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "root_dir")
	})

	t.Run("absolute file resolves without data dir layout", func(t *testing.T) {
		sig := filepath.Join(t.TempDir(), "sig.wav")
		require.NoError(t, os.WriteFile(sig, []byte("RIFF"), 0644))
		path := setup(t, configFor(t.TempDir(), `
  [[feeds.show.signature_rules]]
  file = "`+filepath.ToSlash(sig)+`"
  action = "cut_after"
`))
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.NoError(t, err)
	})

	t.Run("broken rules.json only warns", func(t *testing.T) {
		dataDir := newDataDir(t)
		require.NoError(t, os.WriteFile(filepath.Join(dataDir, "show", "signatures", "rules.json"), []byte(`{"rules":[{"file":"nope.wav","action":"bad"}]}`), 0644))
		path := setup(t, configFor(dataDir, ""))
		defer os.Remove(path)

		_, err := LoadConfig(path)
		require.NoError(t, err)
	})
}

func TestLoadConfig_InvalidCronSchedule(t *testing.T) {
	path := setup(t, `
[feeds]
  [feeds.A]
  url = "https://youtube.com/watch?v=ygIUF678y40&list=PL123"
  cron_schedule = "every day at 3"
`)
	defer os.Remove(path)

	_, err := LoadConfig(path)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invalid cron_schedule "every day at 3" for "A"`)
}

func TestLoadConfig_SkipOptionValidation(t *testing.T) {
	for name, extra := range map[string]string{
		"negative min_votes":    "[feeds.A.custom.sponsorblock]\nenabled = true\ncategories = [\"sponsor\"]\nmin_votes = -2\n",
		"bad silence threshold": "[feeds.A.silence]\nenabled = true\nthreshold_db = 12\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := setup(t, "[server]\ndata_dir = \"/data\"\n\n[feeds.A]\nurl = \"https://www.youtube.com/channel/UC123\"\n"+extra)
			defer os.Remove(path)
			_, err := LoadConfig(path)
			require.Error(t, err)
		})
	}

	path := setup(t, "[server]\ndata_dir = \"/data\"\n\n[feeds.A]\nurl = \"https://www.youtube.com/channel/UC123\"\n[feeds.A.custom.sponsorblock]\nenabled = true\ncategories = [\"sponsor\"]\nmin_votes = 3\n[feeds.A.silence]\nenabled = true\nmin_seconds = 4\n")
	defer os.Remove(path)
	config, err := LoadConfig(path)
	require.NoError(t, err)
	feedConfig := config.Feeds["A"]
	assert.Equal(t, 3, feedConfig.Custom.SponsorBlockConfig().MinVotes)
	assert.True(t, feedConfig.Silence.Enabled)
	assert.EqualValues(t, 4, feedConfig.Silence.MinSeconds)
}
