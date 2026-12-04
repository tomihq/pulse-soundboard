package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/jsonfile"
)

type promptDecision string

const (
	promptShown   promptDecision = "shown"
	promptSkipped promptDecision = "skipped"
)

type State struct {
	Prompts       map[string]promptDecision `json:"prompts,omitempty"`
	Accepted      *Release                  `json:"accepted,omitempty"`
	InstallFailed bool                      `json:"install_failed,omitempty"`
	Ready         bool                      `json:"ready,omitempty"`
}

func (s *State) recordPrompt(version string, decision promptDecision) {
	if s.Prompts == nil {
		s.Prompts = make(map[string]promptDecision)
	}
	s.Prompts[version] = decision
}

type Store struct {
	dir         string
	mu          sync.Mutex
	downloading bool
}

func Open(dir string) (*Store, error) {
	dir = filepath.Join(dir, "updates")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

func (s *Store) State() (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

func (s *Store) read() (State, error) {
	var state State
	err := jsonfile.Read(filepath.Join(s.dir, "state.json"), &state)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return state, err
}

func (s *Store) write(state State) error {
	return jsonfile.Write(filepath.Join(s.dir, "state.json"), state)
}

// MarkNotified records that the automatic prompt was displayed.
func (s *Store) MarkNotified(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	state.recordPrompt(version, promptShown)
	return s.write(state)
}

func (s *Store) Skip(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	state.recordPrompt(version, promptSkipped)
	return s.write(state)
}

// Accept records consent for the exact asset the user was offered.
func (s *Store) Accept(release Release) error {
	if !validRelease(release) {
		return errors.New("invalid update package")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.downloading {
		return errors.New("an update download is already running")
	}
	state, err := s.read()
	if err != nil {
		return err
	}
	if state.Accepted == nil || *state.Accepted != release {
		state.Ready = false
	}
	state.InstallFailed = false
	state.Accepted = &release
	state.recordPrompt(release.Version, promptShown)
	return s.write(state)
}

// Clear removes the pending authorization and package after cancellation or installation.
// Cancel the download context and wait for Download to return before clearing.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.downloading {
		return errors.New("an update download is already running")
	}
	state, err := s.read()
	if err != nil {
		return err
	}
	state.Accepted, state.Ready, state.InstallFailed = nil, false, false
	if err := s.write(state); err != nil {
		return err
	}
	err = os.Remove(filepath.Join(s.dir, "package"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Download stages the accepted package. It can run on a worker goroutine;
// progress is called on that same goroutine.
func (s *Store) Download(ctx context.Context, progress func(received, total int64)) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	return s.download(ctx, progress, fetch)
}

func (s *Store) download(ctx context.Context, progress func(int64, int64), get func(context.Context, string) (*http.Response, error)) error {
	release, err := s.beginDownload()
	if err != nil {
		return err
	}
	defer func() {
		s.mu.Lock()
		s.downloading = false
		s.mu.Unlock()
	}()

	response, err := get(ctx, release.URL())
	if err != nil {
		return err
	}
	defer response.Body.Close()

	file, err := os.CreateTemp(s.dir, "download-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	hash := sha256.New()
	var source io.Reader = io.LimitReader(response.Body, release.Size+1)
	if progress != nil {
		source = &progressReader{source: source, total: release.Size, report: progress}
	}
	size, copyErr := io.Copy(io.MultiWriter(file, hash), source)
	syncErr := file.Sync()
	closeErr := file.Close()
	if err := errors.Join(copyErr, syncErr, closeErr, ctx.Err()); err != nil {
		return err
	}
	if !matches(release, size, hash.Sum(nil)) {
		return errors.New("downloaded update package failed verification")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(s.dir, "package")); err != nil {
		return err
	}
	state.Ready = true
	return s.write(state)
}

func (s *Store) beginDownload() (Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.downloading {
		return Release{}, errors.New("an update download is already running")
	}
	state, err := s.read()
	if err != nil {
		return Release{}, err
	}
	if state.Accepted == nil || !validRelease(*state.Accepted) {
		return Release{}, errors.New("no update package has been accepted")
	}
	if state.Ready {
		state.Ready = false
		if err := s.write(state); err != nil {
			return Release{}, err
		}
	}
	s.downloading = true
	return *state.Accepted, nil
}

// Pending returns the path and metadata of an intact staged package, if any.
func (s *Store) Pending() (string, *Release, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil || !state.Ready || state.Accepted == nil {
		return "", nil, err
	}
	r := *state.Accepted
	invalid := func(err error) (string, *Release, error) {
		state.Ready, state.InstallFailed = false, true
		return "", nil, errors.Join(err, s.write(state))
	}
	if !validRelease(r) {
		return invalid(errors.New("invalid staged update metadata"))
	}
	path := filepath.Join(s.dir, "package")
	file, err := os.Open(path)
	if err != nil {
		return invalid(err)
	}
	defer file.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, io.LimitReader(file, r.Size+1))
	if err != nil {
		return "", nil, err
	}
	if !matches(r, size, hash.Sum(nil)) {
		return invalid(fmt.Errorf("staged update %s failed verification", r.Version))
	}
	return path, &r, nil
}

func matches(release Release, size int64, digest []byte) bool {
	return size == release.Size && strings.EqualFold(release.Digest, "sha256:"+hex.EncodeToString(digest))
}

type progressReader struct {
	source io.Reader
	total  int64
	read   int64
	report func(int64, int64)
}

func (p *progressReader) Read(buffer []byte) (int, error) {
	n, err := p.source.Read(buffer)
	if n > 0 {
		p.read += int64(n)
		p.report(min(p.read, p.total), p.total)
	}
	return n, err
}

// RecordInstallFailure prevents an automatic retry at every startup.
func (s *Store) RecordInstallFailure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	state.InstallFailed = true
	return s.write(state)
}

func (s *Store) RetryInstall() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, err := s.read()
	if err != nil {
		return err
	}
	state.InstallFailed = false
	return s.write(state)
}

// BootPackage returns a verified update eligible for automatic application on this launch.
func (s *Store) BootPackage(target Target, installed string) (string, error) {
	if target.Package == 0 || !versionPattern.MatchString(installed) {
		return "", nil
	}
	state, err := s.State()
	if err != nil || state.Accepted == nil {
		return "", err
	}
	if packageVersion(state.Accepted.Tag, state.Accepted.Asset, target.Package) != state.Accepted.Version {
		return "", nil
	}
	if !target.Eligible(installed, *state.Accepted) {
		return "", s.Clear()
	}
	if state.InstallFailed || !state.Ready {
		return "", nil
	}
	path, _, err := s.Pending()
	return path, err
}
