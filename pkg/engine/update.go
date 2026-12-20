package engine

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/errors"
	log "github.com/sirupsen/logrus"

	"github.com/mxpv/podsync/pkg/mgmtstore"
)

const (
	// maxBinaryBytes bounds a download; yt-dlp releases are a few tens of megabytes.
	maxBinaryBytes = 512 << 20
	maxSumsBytes   = 1 << 20
	versionTimeout = time.Minute
)

// versionID is what a kept binary's --version must print. It is also its directory name.
var versionID = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

// Source is where self-update fetches a release: BaseURL + "SHA2-256SUMS" lists the checksums,
// and BaseURL + the binary's asset name is the binary.
type Source struct {
	Client  *http.Client
	BaseURL string
}

// DefaultSource is the latest yt-dlp release on GitHub.
func DefaultSource() Source {
	return Source{
		Client:  &http.Client{Timeout: 10 * time.Minute},
		BaseURL: "https://github.com/yt-dlp/yt-dlp/releases/latest/download/",
	}
}

// Run checks for a new release now and every UpdatePeriod until ctx ends. With self-update off
// it returns at once and fetches nothing.
func (r *Room) Run(ctx context.Context) {
	if !r.opts.SelfUpdate {
		return
	}
	for {
		if installed, err := r.Update(ctx); err != nil {
			log.WithError(err).Error("engine: downloader self-update failed")
		} else if installed != "" {
			log.WithField("version", installed).Info("engine: downloader self-update installed a new version")
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(UpdatePeriod):
		}
	}
}

// Update fetches the latest release and keeps it when it is new. It runs at once unless a binary
// is pinned. It returns the version installed, or "" when nothing changed. With self-update off
// it returns ErrDisabled and fetches nothing.
func (r *Room) Update(ctx context.Context) (string, error) {
	if !r.opts.SelfUpdate {
		return "", ErrDisabled
	}
	want, err := r.releaseChecksum(ctx)
	if err != nil {
		return "", err
	}
	r.mu.Lock()
	state, err := r.opts.Store.EngineState(ctx)
	r.mu.Unlock()
	if err != nil {
		return "", err
	}
	for _, v := range state.Versions {
		if v.SHA256 == want && r.available(v.ID) {
			return "", nil // already kept
		}
	}

	incoming, err := os.MkdirTemp(r.opts.Dir, ".incoming-")
	if err != nil {
		return "", errors.Wrap(err, "prepare a download directory")
	}
	defer os.RemoveAll(incoming) // empty once the version is moved into place
	path := filepath.Join(incoming, binaryName())
	if err := r.download(ctx, path, want); err != nil {
		return "", err
	}
	id, err := versionOf(ctx, path)
	if err != nil {
		return "", err
	}
	return r.install(ctx, incoming, mgmtstore.EngineVersion{ID: id, SHA256: want, InstalledAt: r.opts.Now().UTC()})
}

// install moves a verified download into place and records it, under the lock.
func (r *Room) install(ctx context.Context, incoming string, version mgmtstore.EngineVersion) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	state, err := r.opts.Store.EngineState(ctx)
	if err != nil {
		return "", err
	}
	restore := kept(state, version.ID)
	if restore && r.available(version.ID) {
		return "", nil
	}
	target := filepath.Join(r.opts.Dir, version.ID)
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.Rename(incoming, target); err != nil {
		return "", errors.Wrap(err, "move the new downloader version into place")
	}
	if restore {
		// A kept version whose binary went missing gets it back; nothing else changes.
		if err := r.opts.Store.ApplyEngineChange(ctx, mgmtstore.EngineChange{Active: state.Active, Pinned: state.Pinned, Events: []mgmtstore.EngineEvent{
			{Action: mgmtstore.EngineInstalled, Version: version.ID, Detail: "Restored the missing binary."},
		}}); err != nil {
			return "", err
		}
		r.use(state)
		return version.ID, nil
	}
	change := planInstall(state, version)
	if err := r.opts.Store.ApplyEngineChange(ctx, change); err != nil {
		_ = os.RemoveAll(target)
		return "", err
	}
	for _, id := range change.Remove {
		if err := os.RemoveAll(filepath.Join(r.opts.Dir, id)); err != nil {
			log.WithError(err).WithField("version", id).Warn("engine: could not remove a pruned version; it is removed at the next start")
		}
	}
	if change.Active != state.Active {
		state.Active = change.Active
		r.use(state)
	}
	return version.ID, nil
}

// releaseChecksum reads the release's SHA-256 for this platform's binary.
func (r *Room) releaseChecksum(ctx context.Context) (string, error) {
	body, err := r.fetch(ctx, "SHA2-256SUMS")
	if err != nil {
		return "", err
	}
	defer body.Close()
	scanner := bufio.NewScanner(io.LimitReader(body, maxSumsBytes))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == binaryName() {
			sum := strings.ToLower(fields[0])
			if len(sum) == sha256.Size*2 {
				return sum, nil
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return "", errors.Wrap(err, "read the release checksums")
	}
	return "", errors.Errorf("the release lists no checksum for %s", binaryName())
}

// download writes the release binary to path and checks it against want.
func (r *Room) download(ctx context.Context, path, want string) error {
	body, err := r.fetch(ctx, binaryName())
	if err != nil {
		return err
	}
	defer body.Close()
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700)
	if err != nil {
		return err
	}
	hash := sha256.New()
	written, err := io.Copy(io.MultiWriter(file, hash), io.LimitReader(body, maxBinaryBytes+1))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return errors.Wrap(err, "download the downloader binary")
	}
	if written > maxBinaryBytes {
		return errors.New("the downloader binary is larger than Podsync accepts")
	}
	if got := hex.EncodeToString(hash.Sum(nil)); got != want {
		return errors.Errorf("the downloaded binary's SHA-256 is %s, but the release lists %s", got, want)
	}
	return nil
}

func (r *Room) fetch(ctx context.Context, name string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.opts.Source.BaseURL+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := r.opts.Source.Client.Do(req)
	if err != nil {
		return nil, errors.Wrapf(err, "fetch %s", name)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, errors.Errorf("fetch %s: %s", name, resp.Status)
	}
	return resp.Body, nil
}

// versionOf runs a downloaded binary with --version. A binary that does not run, or prints
// something that is not a version, is refused.
func versionOf(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil {
		return "", errors.Wrap(err, "the downloaded binary does not run")
	}
	id := strings.TrimSpace(string(out))
	if !versionID.MatchString(id) || id == mgmtstore.EngineSystem {
		return "", errors.Errorf("the downloaded binary printed %q, which is not a version", id)
	}
	return id, nil
}
