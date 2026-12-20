package mgmtstore

// The durability gate from docs/wayfinder/tickets/0011-management-database-choice.md: committed
// writes must survive. It runs on Linux, Windows, macOS, and arm. If it fails on any of them, the
// management store falls back to Badger.

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	childEnvPath  = "MGMTSTORE_DURABILITY_CHILD_DB"
	childEnvStart = "MGMTSTORE_DURABILITY_CHILD_START"
)

func createDurabilityTable(t *testing.T, s *Store) {
	t.Helper()
	_, err := s.db().Exec(`CREATE TABLE IF NOT EXISTS durability (id INTEGER PRIMARY KEY, payload TEXT NOT NULL)`)
	require.NoError(t, err)
}

// TestDurabilityChildProcess is the writer that TestDurabilityCommittedWritesSurviveKill starts in
// a separate process. Run directly, it skips.
func TestDurabilityChildProcess(t *testing.T) {
	path := os.Getenv(childEnvPath)
	if path == "" {
		t.Skip("only runs as the child of TestDurabilityCommittedWritesSurviveKill")
	}
	start, err := strconv.Atoi(os.Getenv(childEnvStart))
	require.NoError(t, err)

	s, err := openTest(path)
	require.NoError(t, err)
	createDurabilityTable(t, s)

	// Commit one row at a time, and report each id only after its commit returns.
	for id := start; ; id++ {
		tx, err := s.db().Begin()
		require.NoError(t, err)
		_, err = tx.Exec(`INSERT INTO durability (id, payload) VALUES (?, ?)`, id, strings.Repeat("x", 512))
		require.NoError(t, err)
		require.NoError(t, tx.Commit())
		_, _ = fmt.Fprintf(os.Stdout, "committed %d\n", id)
	}
}

// TestDurabilityCommittedWritesSurviveKill kills a writer process mid-stream, three times, and
// checks that every row it reported as committed is still there after reopening.
func TestDurabilityCommittedWritesSurviveKill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "durability.db")
	reported := map[int]bool{}
	next := 1

	for round := 0; round < 3; round++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestDurabilityChildProcess$", "-test.count=1")
		cmd.Env = append(os.Environ(), childEnvPath+"="+path, childEnvStart+"="+strconv.Itoa(next))
		stdout, err := cmd.StdoutPipe()
		require.NoError(t, err)
		require.NoError(t, cmd.Start())

		scanner := bufio.NewScanner(stdout)
		seen := 0
		for scanner.Scan() && seen < 300 {
			line := scanner.Text()
			if !strings.HasPrefix(line, "committed ") {
				continue
			}
			id, err := strconv.Atoi(strings.TrimPrefix(line, "committed "))
			require.NoError(t, err)
			reported[id] = true
			if id >= next {
				next = id + 1
			}
			seen++
		}
		require.NoError(t, cmd.Process.Kill())
		_ = cmd.Wait()
		require.Equal(t, 300, seen, "round %d: the child stopped before reporting 300 commits", round)

		s, err := openTest(path)
		require.NoError(t, err, "round %d: reopen after kill", round)
		var missing []int
		for id := range reported {
			var found int
			err := s.db().QueryRow(`SELECT COUNT(*) FROM durability WHERE id = ?`, id).Scan(&found)
			require.NoError(t, err)
			if found != 1 {
				missing = append(missing, id)
			}
		}
		require.NoError(t, s.Close())
		assert.Empty(t, missing, "round %d: committed rows lost after kill", round)

		// The child may have committed rows after the last one it reported. Start past them.
		var maxID int
		s, err = openTest(path)
		require.NoError(t, err)
		require.NoError(t, s.db().QueryRow(`SELECT COALESCE(MAX(id), 0) FROM durability`).Scan(&maxID))
		require.NoError(t, s.Close())
		next = maxID + 1
	}
	assert.Len(t, reported, 900)
}

// TestDurabilityConcurrentWriters commits from several goroutines at once, closes, reopens, and
// checks the row count.
func TestDurabilityConcurrentWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.db")
	s, err := openTest(path)
	require.NoError(t, err)
	createDurabilityTable(t, s)

	const writers, perWriter = 8, 250
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for w := 0; w < writers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for i := 0; i < perWriter; i++ {
				if _, err := s.db().Exec(`INSERT INTO durability (id, payload) VALUES (?, ?)`, w*perWriter+i+1, "row"); err != nil {
					errs <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	require.NoError(t, s.Close())

	s, err = openTest(path)
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	var count int
	require.NoError(t, s.db().QueryRow(`SELECT COUNT(*) FROM durability`).Scan(&count))
	assert.Equal(t, writers*perWriter, count)
}

// TestOpenAppliesDurablePragmas confirms each connection runs with the durable settings.
func TestOpenAppliesDurablePragmas(t *testing.T) {
	s, err := openTest(filepath.Join(t.TempDir(), "pragmas.db"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	var journal string
	require.NoError(t, s.db().QueryRow(`PRAGMA journal_mode`).Scan(&journal))
	assert.Equal(t, "wal", strings.ToLower(journal))

	var synchronous, foreignKeys int
	require.NoError(t, s.db().QueryRow(`PRAGMA synchronous`).Scan(&synchronous))
	assert.Equal(t, 2, synchronous, "synchronous = FULL")
	require.NoError(t, s.db().QueryRow(`PRAGMA foreign_keys`).Scan(&foreignKeys))
	assert.Equal(t, 1, foreignKeys)
}

// openTest opens and migrates a store, for tests that do not need the backup list.
func openTest(path string) (*Store, error) {
	s, _, err := Open(context.Background(), path)
	return s, err
}
