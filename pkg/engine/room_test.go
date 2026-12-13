package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

// release is a fake release server. Its binary is a shell script that prints version.
type release struct {
	mu        sync.Mutex
	version   string
	sumFor    func(binary []byte) string // nil: the binary's real checksum
	binaries  atomic.Int32               // binary downloads served
	beforeBin func()                     // runs before the binary is served
}

func script(version string) []byte { return []byte("#!/bin/sh\necho " + version + "\n") }

func (rel *release) set(version string) {
	rel.mu.Lock()
	defer rel.mu.Unlock()
	rel.version = version
}

func (rel *release) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rel.mu.Lock()
	binary := script(rel.version)
	sumFor, before := rel.sumFor, rel.beforeBin
	rel.mu.Unlock()
	switch filepath.Base(r.URL.Path) {
	case "SHA2-256SUMS":
		sum := sha256.Sum256(binary)
		listed := hex.EncodeToString(sum[:])
		if sumFor != nil {
			listed = sumFor(binary)
		}
		_, _ = fmt.Fprintf(w, "%s  yt-dlp.tar.gz\n%s  %s\n", listed, listed, binaryName())
	case binaryName():
		if before != nil {
			before()
		}
		rel.binaries.Add(1)
		_, _ = w.Write(binary)
	default:
		http.NotFound(w, r)
	}
}

type fixture struct {
	room  *Room
	store *mgmtstore.Store
	dir   string
	rel   *release
	used  atomic.Value // the last path handed to Use
	clock atomic.Int64
}

func needShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake downloader is a POSIX shell script")
	}
}

func newFixture(t *testing.T, opts Options) *fixture {
	t.Helper()
	ctx := context.Background()
	store, _, err := mgmtstore.Open(ctx, filepath.Join(t.TempDir(), "management.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	return openFixture(t, store, opts)
}

func openFixture(t *testing.T, store *mgmtstore.Store, opts Options) *fixture {
	t.Helper()
	f := &fixture{store: store, dir: opts.Dir, rel: &release{version: "2026.01.01"}}
	if f.dir == "" {
		f.dir = filepath.Join(t.TempDir(), "engines")
	}
	server := httptest.NewServer(f.rel)
	t.Cleanup(server.Close)
	f.clock.Store(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	opts.Store, opts.Dir, opts.System = store, f.dir, "/usr/local/bin/yt-dlp"
	if opts.Source.Client == nil {
		opts.Source = Source{Client: server.Client(), BaseURL: server.URL + "/latest/"}
	}
	opts.Use = func(path string) { f.used.Store(path) }
	opts.Now = func() time.Time { return time.Unix(0, f.clock.Add(int64(time.Hour))).UTC() }
	room, err := Open(context.Background(), opts)
	require.NoError(t, err)
	f.room = room
	return f
}

// install publishes version and runs a self-update.
func (f *fixture) install(t *testing.T, version string) {
	t.Helper()
	f.rel.set(version)
	installed, err := f.room.Update(context.Background())
	require.NoError(t, err)
	require.Equal(t, version, installed)
}

func (f *fixture) state(t *testing.T) mgmtstore.EngineState {
	t.Helper()
	state, err := f.store.EngineState(context.Background())
	require.NoError(t, err)
	return state
}

func (f *fixture) keptIDs(t *testing.T) []string {
	t.Helper()
	versions := f.state(t).Versions
	ids := make([]string, 0, len(versions))
	for _, v := range versions {
		ids = append(ids, v.ID)
	}
	return ids
}

func (f *fixture) onDisk(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(f.dir)
	require.NoError(t, err)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func (f *fixture) actions(t *testing.T) []string {
	t.Helper()
	events, err := f.store.EngineHistory(context.Background(), 100)
	require.NoError(t, err)
	var out []string
	for i := len(events) - 1; i >= 0; i-- {
		out = append(out, events[i].Action+" "+events[i].Version)
	}
	return out
}

func (f *fixture) binary(id string) string { return filepath.Join(f.dir, id, binaryName()) }

// failingTransport fails the test on any request.
type failingTransport struct{ t *testing.T }

func (ft failingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	ft.t.Errorf("self-update made a request while off: %s %s", r.Method, r.URL)
	return nil, errors.New("no requests allowed")
}

func TestSelfUpdateOffFetchesNothing(t *testing.T) {
	for name, opts := range map[string]Options{
		"default":                    {},
		"custom binary turns it off": {SelfUpdate: true, Custom: true},
	} {
		t.Run(name, func(t *testing.T) {
			opts.Source = Source{Client: &http.Client{Transport: failingTransport{t}}, BaseURL: "https://github.invalid/"}
			f := newFixture(t, opts)

			_, err := f.room.Update(context.Background())
			assert.ErrorIs(t, err, ErrDisabled)

			done := make(chan struct{})
			go func() { f.room.Run(context.Background()); close(done) }()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("Run kept going with self-update off")
			}
			snapshot, err := f.room.Snapshot(context.Background())
			require.NoError(t, err)
			assert.False(t, snapshot.SelfUpdate)
			assert.Equal(t, mgmtstore.EngineSystem, snapshot.Running)
			assert.Equal(t, "/usr/local/bin/yt-dlp", f.used.Load(), "the deployment's binary runs")
		})
	}
}

func TestSelfUpdateKeepsTheThreeNewest(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	for _, v := range []string{"2026.01.01", "2026.02.01", "2026.03.01", "2026.04.01", "2026.05.01"} {
		f.install(t, v)
		assert.Equal(t, f.binary(v), f.used.Load(), "a new version runs at once")
	}
	assert.Equal(t, []string{"2026.05.01", "2026.04.01", "2026.03.01"}, f.keptIDs(t))
	assert.ElementsMatch(t, []string{"2026.05.01", "2026.04.01", "2026.03.01"}, f.onDisk(t), "pruned binaries are deleted")
	assert.Equal(t, "2026.05.01", f.state(t).Active)
	assert.Equal(t, []string{
		"installed 2026.01.01", "installed 2026.02.01", "installed 2026.03.01",
		"installed 2026.04.01", "pruned 2026.01.01", "installed 2026.05.01", "pruned 2026.02.01",
	}, f.actions(t))

	served := f.rel.binaries.Load()
	installed, err := f.room.Update(context.Background())
	require.NoError(t, err)
	assert.Empty(t, installed, "an unchanged release is not installed again")
	assert.Equal(t, served, f.rel.binaries.Load(), "nor downloaded")
}

func TestPinnedVersionIsNeverPrunedOrReplaced(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	f.install(t, "2026.02.01")
	require.NoError(t, f.room.Pin(context.Background(), "2026.01.01", "alice"))
	assert.Equal(t, f.binary("2026.01.01"), f.used.Load(), "pinning an older version rolls back to it")

	for _, v := range []string{"2026.03.01", "2026.04.01", "2026.05.01", "2026.06.01"} {
		f.install(t, v)
		assert.Equal(t, f.binary("2026.01.01"), f.used.Load(), "self-update does not replace a pinned version")
	}
	state := f.state(t)
	assert.Equal(t, "2026.01.01", state.Active)
	assert.True(t, state.Pinned)
	assert.Equal(t, []string{"2026.06.01", "2026.05.01", "2026.01.01"}, f.keptIDs(t), "the pin plus the two newest")
	assert.ElementsMatch(t, f.keptIDs(t), f.onDisk(t))

	events, err := f.store.EngineHistory(context.Background(), 1)
	require.NoError(t, err)
	assert.Equal(t, "pruned", events[0].Action)
	snapshot, err := f.room.Snapshot(context.Background())
	require.NoError(t, err)
	var details []string
	for _, e := range snapshot.History {
		if e.Action == mgmtstore.EngineInstalled && e.Detail != "" {
			details = append(details, e.Version+": "+e.Detail)
		}
	}
	assert.Contains(t, details, "2026.06.01: Kept, not used: 2026.01.01 is pinned.")

	var pin *PinnedError
	assert.ErrorAs(t, f.room.Rollback(context.Background(), "2026.06.01", "alice"), &pin)
	assert.ErrorAs(t, f.room.Pin(context.Background(), "2026.06.01", "alice"), &pin)
	assert.Equal(t, "2026.01.01", pin.Pinned)

	require.NoError(t, f.room.Unpin(context.Background(), "alice"))
	assert.Equal(t, f.binary("2026.01.01"), f.used.Load(), "unpinning does not switch binaries")
	f.install(t, "2026.07.01")
	assert.Equal(t, []string{"2026.07.01", "2026.06.01", "2026.05.01"}, f.keptIDs(t), "once unpinned it is pruned like any other")
}

func TestRollbackSwitchesTheBinaryAndRecordsIt(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	f.install(t, "2026.02.01")

	require.NoError(t, f.room.Rollback(context.Background(), "2026.01.01", "alice"))
	assert.Equal(t, "2026.01.01", f.state(t).Active)
	assert.Equal(t, f.binary("2026.01.01"), f.used.Load())

	require.NoError(t, f.room.Rollback(context.Background(), mgmtstore.EngineSystem, "alice"))
	assert.Equal(t, "/usr/local/bin/yt-dlp", f.used.Load(), "the deployment's binary can be rolled back to")

	events, err := f.store.EngineHistory(context.Background(), 2)
	require.NoError(t, err)
	assert.Equal(t, mgmtstore.EngineEvent{ID: events[0].ID, Action: "rolled_back", Version: "system", Previous: "2026.01.01", Actor: "alice", RecordedAt: events[0].RecordedAt}, events[0])
	assert.Equal(t, mgmtstore.EngineEvent{ID: events[1].ID, Action: "rolled_back", Version: "2026.01.01", Previous: "2026.02.01", Actor: "alice", RecordedAt: events[1].RecordedAt}, events[1])

	before := f.actions(t)
	require.NoError(t, f.room.Rollback(context.Background(), mgmtstore.EngineSystem, "alice"))
	assert.Equal(t, before, f.actions(t), "rolling back to what runs records nothing")
	assert.ErrorIs(t, f.room.Rollback(context.Background(), "2020.01.01", "alice"), ErrUnknownVersion)
}

func TestRollbackToAMissingBinaryIsRefused(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	f.install(t, "2026.02.01")
	require.NoError(t, os.RemoveAll(filepath.Join(f.dir, "2026.01.01")))
	before := f.actions(t)

	assert.ErrorIs(t, f.room.Rollback(context.Background(), "2026.01.01", "alice"), ErrMissingBinary)
	assert.ErrorIs(t, f.room.Pin(context.Background(), "2026.01.01", "alice"), ErrMissingBinary)
	assert.Equal(t, "2026.02.01", f.state(t).Active)
	assert.Equal(t, f.binary("2026.02.01"), f.used.Load())
	assert.Equal(t, before, f.actions(t), "a refused rollback records nothing")

	snapshot, err := f.room.Snapshot(context.Background())
	require.NoError(t, err)
	assert.False(t, snapshot.Versions[1].Available)
}

func TestCustomBinaryRefusesChanges(t *testing.T) {
	f := newFixture(t, Options{Custom: true})
	assert.ErrorIs(t, f.room.Rollback(context.Background(), mgmtstore.EngineSystem, "alice"), ErrCustomBinary)
	assert.ErrorIs(t, f.room.Pin(context.Background(), mgmtstore.EngineSystem, "alice"), ErrCustomBinary)
	assert.ErrorIs(t, f.room.Unpin(context.Background(), "alice"), ErrCustomBinary)
}

func TestABadDownloadIsNotKept(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.rel.mu.Lock()
	f.rel.sumFor = func([]byte) string { return hex.EncodeToString(make([]byte, sha256.Size)) }
	f.rel.mu.Unlock()
	_, err := f.room.Update(context.Background())
	assert.ErrorContains(t, err, "SHA-256")
	assert.Empty(t, f.keptIDs(t))
	assert.Empty(t, f.onDisk(t), "the download is removed")

	f.rel.mu.Lock()
	f.rel.sumFor = nil
	f.rel.mu.Unlock()
	f.rel.set("not a version")
	_, err = f.room.Update(context.Background())
	assert.ErrorContains(t, err, "not a version")
	assert.Empty(t, f.onDisk(t))
}

func TestOpenRemovesStrayFilesAndSurvivesAMissingActiveBinary(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	require.NoError(t, os.MkdirAll(filepath.Join(f.dir, ".incoming-123"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(f.dir, "2019.01.01"), 0o700))
	require.NoError(t, os.Remove(f.binary("2026.01.01")))

	again := openFixture(t, f.store, Options{Dir: f.dir})
	assert.Equal(t, []string{"2026.01.01"}, again.onDisk(t))
	assert.Equal(t, "/usr/local/bin/yt-dlp", again.used.Load(), "a missing active binary falls back to the deployment's")
	snapshot, err := again.room.Snapshot(context.Background())
	require.NoError(t, err)
	assert.Equal(t, mgmtstore.EngineSystem, snapshot.Running)
}

// A pin made while a self-update downloads wins: the download is kept but does not run.
func TestPinDuringADownloadWins(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	started, release := make(chan struct{}), make(chan struct{})
	f.rel.mu.Lock()
	f.rel.beforeBin = func() { close(started); <-release }
	f.rel.mu.Unlock()
	f.rel.set("2026.02.01")

	done := make(chan error)
	go func() { _, err := f.room.Update(context.Background()); done <- err }()
	<-started
	require.NoError(t, f.room.Pin(context.Background(), "2026.01.01", "alice"))
	close(release)
	require.NoError(t, <-done)

	state := f.state(t)
	assert.Equal(t, "2026.01.01", state.Active)
	assert.True(t, state.Pinned)
	assert.Equal(t, []string{"2026.02.01", "2026.01.01"}, f.keptIDs(t))
	assert.Equal(t, f.binary("2026.01.01"), f.used.Load())
}

// Self-updates race rollbacks, pins and unpins. Whatever the interleaving, the kept set stays
// within Keep, matches the disk, holds the active version, and the binary in use is the active one.
func TestUpdatesRaceRollbacksAndPins(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	ctx := context.Background()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 2; i <= 12; i++ {
			f.rel.set(fmt.Sprintf("2026.%02d.01", i))
			_, _ = f.room.Update(ctx)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 60; i++ {
			state, err := f.store.EngineState(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			target := mgmtstore.EngineSystem
			if len(state.Versions) > 0 {
				target = state.Versions[len(state.Versions)-1].ID
			}
			switch i % 3 {
			case 0:
				_ = f.room.Rollback(ctx, target, "alice")
			case 1:
				_ = f.room.Pin(ctx, target, "alice")
			default:
				_ = f.room.Unpin(ctx, "alice")
			}
		}
	}()
	wg.Wait()

	state := f.state(t)
	ids := f.keptIDs(t)
	assert.LessOrEqual(t, len(ids), Keep)
	assert.ElementsMatch(t, ids, f.onDisk(t))
	if state.Active != mgmtstore.EngineSystem {
		assert.Contains(t, ids, state.Active)
		assert.Equal(t, f.binary(state.Active), f.used.Load())
	} else {
		assert.Equal(t, "/usr/local/bin/yt-dlp", f.used.Load())
	}
	sorted := append([]string{}, ids...)
	sort.Sort(sort.Reverse(sort.StringSlice(sorted)))
	assert.Equal(t, sorted, ids, "newest first")
}

// A kept version whose binary was deleted gets it back from the next self-update, and runs again
// if it was the active one.
func TestSelfUpdateRestoresAMissingBinary(t *testing.T) {
	needShell(t)
	f := newFixture(t, Options{SelfUpdate: true})
	f.install(t, "2026.01.01")
	require.NoError(t, os.RemoveAll(filepath.Join(f.dir, "2026.01.01")))
	again := openFixture(t, f.store, Options{Dir: f.dir, SelfUpdate: true})
	assert.Equal(t, "/usr/local/bin/yt-dlp", again.used.Load())

	again.rel.set("2026.01.01")
	installed, err := again.room.Update(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "2026.01.01", installed)
	assert.Equal(t, again.binary("2026.01.01"), again.used.Load(), "the restored binary runs again")
	assert.Equal(t, []string{"2026.01.01"}, again.keptIDs(t))
	assert.Equal(t, []string{"installed 2026.01.01", "installed 2026.01.01"}, again.actions(t))
}
