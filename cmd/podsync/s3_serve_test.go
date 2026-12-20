package main

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	log "github.com/sirupsen/logrus"
	"github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/fs"
)

const s3Base = `
[server]
hostname = "https://podcasts.example.test"
port = 8080

[storage]
type = "s3"

[storage.s3]
endpoint_url = "https://s3.example.test"
region = "us-east-1"
bucket = "podsync"
`

func loadS3(t *testing.T, extra string) (*Config, error) {
	t.Helper()
	return loadConfigData(filepath.Join(t.TempDir(), "config.toml"), []byte(s3Base+extra))
}

func TestS3ServeDefaultsToBucket(t *testing.T) {
	cfg, err := loadS3(t, "")
	require.NoError(t, err)
	assert.Equal(t, fs.S3ServeBucket, cfg.Storage.S3.Serve, "existing S3 deployments keep serving from the bucket")
	assert.False(t, cfg.webServerRuns())
}

func TestS3ServePodsyncRunsTheWebServer(t *testing.T) {
	cfg, err := loadS3(t, "serve = \"podsync\"\n")
	require.NoError(t, err)
	assert.Equal(t, fs.S3ServePodsync, cfg.Storage.S3.Serve)
	assert.True(t, cfg.webServerRuns())
}

func TestS3ServeRejectsUnknownValues(t *testing.T) {
	_, err := loadS3(t, "serve = \"cdn\"\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "storage.s3.serve")
}

// The admin interface needs its own port whenever the web server runs.
func TestAdminPortMustDifferWhenPodsyncServesTheBucket(t *testing.T) {
	admin := "\n[admin]\nenabled = true\nport = 8080\nauth = \"proxy\"\ntrusted_proxies = [\"10.0.0.1\"]\n"

	_, err := loadS3(t, admin)
	assert.NoError(t, err, "bucket mode has no web server, so the port is free for the admin interface")

	_, err = loadS3(t, "serve = \"podsync\"\n"+admin)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "admin.port")
}

func TestLocalStorageRunsTheWebServer(t *testing.T) {
	cfg, err := loadConfigData(filepath.Join(t.TempDir(), "config.toml"), []byte("[server]\nport = 8080\n"))
	require.NoError(t, err)
	assert.True(t, cfg.webServerRuns())
}

type fakeProbe struct {
	public, checked bool
	err             error
}

func (p fakeProbe) ProbePublic(context.Context) (bool, bool, error) {
	return p.public, p.checked, p.err
}

func TestWarnIfBucketIsPublic(t *testing.T) {
	hook := test.NewGlobal()
	t.Cleanup(hook.Reset)
	level := log.GetLevel()
	log.SetLevel(log.DebugLevel)
	t.Cleanup(func() { log.SetLevel(level) })

	cases := map[string]struct {
		probe fakeProbe
		level log.Level
		text  string
	}{
		"public":      {fakeProbe{public: true, checked: true}, log.WarnLevel, "answers anonymous requests"},
		"private":     {fakeProbe{checked: true}, log.InfoLevel, "refuses anonymous requests"},
		"empty":       {fakeProbe{}, log.DebugLevel, "empty"},
		"unreachable": {fakeProbe{err: errors.New("timeout")}, log.WarnLevel, "could not check"},
	}
	for name, c := range cases {
		hook.Reset()
		warnIfBucketIsPublic(context.Background(), c.probe)
		entry := hook.LastEntry()
		require.NotNil(t, entry, name)
		assert.Equal(t, c.level, entry.Level, name)
		assert.Contains(t, entry.Message, c.text, name)
	}
}
