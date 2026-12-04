package board

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func TestPlaybackOverlapsAndStopsOnlyFinishedOrRemovedSound(t *testing.T) {
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(source, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	second, err = lib.AssignShortcut(second.ID, "F9")
	if err != nil {
		t.Fatal(err)
	}

	var completed []func(error)
	var stopped []string
	output := func(_ context.Context, path string, _ float64, done func(error)) (Output, error) {
		completed = append(completed, done)
		return Output{Stop: func() { stopped = append(stopped, path) }}, nil
	}
	player := NewPlayback(context.Background(), lib, output, func() {})
	defer player.Stop()
	if _, err := player.PlayID(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, err := player.PlayShortcut("F9"); !found || err != nil {
		t.Fatalf("play by shortcut: found = %v, err = %v", found, err)
	}
	if len(stopped) != 0 || !player.SoundState(first.ID).HasPlayback || !player.SoundState(second.ID).HasPlayback {
		t.Fatal("both buttons should be playing")
	}
	completed[0](nil)
	results := player.Finished()
	if len(results) != 1 || results[0].Sound.ID != first.ID || !player.SoundState(second.ID).HasPlayback {
		t.Fatalf("completions = %+v, second state = %+v", results, player.SoundState(second.ID))
	}
	if len(stopped) != 1 || stopped[0] != lib.Path(first) {
		t.Fatalf("after first completion, stopped = %v", stopped)
	}
	if err := player.Remove(second.ID); err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 2 || stopped[1] != lib.Path(second) || player.State().HasPlayback {
		t.Fatalf("after removing the active sound, stopped = %v, active = %v", stopped, player.State().HasPlayback)
	}
}

func TestPauseResumeAndStopTransitions(t *testing.T) {
	player := NewPlayback(context.Background(), nil, nil, func() {})
	if err := player.TogglePause(); err == nil {
		t.Fatal("pausing an idle board should fail")
	}
	sound := library.Sound{ID: 5}
	var stopped, paused bool
	var completion func(error)
	var nextError error
	if err := player.Start(sound, func(done func(error)) (Output, error) {
		completion = done
		return Output{
			Stop: func() { stopped = true },
			SetPaused: func(value bool) error {
				if nextError != nil {
					return nextError
				}
				paused = value
				return nil
			},
		}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := player.State(); got != (PlaybackState{CanPause: true, HasPlayback: true}) {
		t.Fatalf("playing state = %+v", got)
	}
	if err := player.TogglePause(); err != nil || !paused || !player.State().Paused {
		t.Fatalf("pause = %v, state = %+v, output paused = %v", err, player.State(), paused)
	}
	nextError = errors.New("output busy")
	if err := player.TogglePause(); !errors.Is(err, nextError) || !player.State().Paused {
		t.Fatalf("a rejected resume changed the state: %v, %+v", err, player.State())
	}
	nextError = nil
	if err := player.TogglePause(); err != nil || paused || player.State().Paused {
		t.Fatalf("resume = %v, state = %+v, output paused = %v", err, player.State(), paused)
	}
	if err := player.TogglePause(); err != nil {
		t.Fatal(err)
	}
	player.Stop()
	completion(nil)
	if finished := len(player.Finished()); !stopped || finished != 0 || player.State() != (PlaybackState{}) {
		t.Fatalf("stopping a paused run = stopped %v, finished %d, state %+v", stopped, finished, player.State())
	}
}

func TestGainIsReadAtEachTrigger(t *testing.T) {
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(source, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	sound, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.AssignShortcut(sound.ID, "F9"); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetMasterVolume(80); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetClipVolume(sound.ID, 35); err != nil {
		t.Fatal(err)
	}
	var gains []float64
	output := func(_ context.Context, _ string, gain float64, _ func(error)) (Output, error) {
		gains = append(gains, gain)
		return Output{Stop: func() {}}, nil
	}
	player := NewPlayback(context.Background(), lib, output, func() {})
	defer player.Stop()
	if _, err := player.PlayID(sound.ID); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetMasterVolume(0); err != nil {
		t.Fatal(err)
	}
	if len(gains) != 1 || gains[0] != 0.28 || !player.SoundState(sound.ID).HasPlayback {
		t.Fatalf("editing the master changed the active run: gains = %v, active = %v", gains, player.State().HasPlayback)
	}
	if _, found, err := player.PlayShortcut("F9"); !found || err != nil {
		t.Fatalf("play by shortcut: found = %v, err = %v", found, err)
	}
	if len(gains) != 2 || gains[1] != 0 {
		t.Fatalf("next run did not receive mute gain: %v", gains)
	}
}

func TestDuplicatedSoundUsesItsOwnVolumeAndKeepsPlayingWhenSiblingIsRemoved(t *testing.T) {
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "clip.wav")
	if err := os.WriteFile(source, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	sound, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := lib.Duplicate(sound.ID, i18n.English)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetClipVolume(duplicate.ID, 35); err != nil {
		t.Fatal(err)
	}

	sharedPath := lib.Path(sound)
	var gain float64
	stops := 0
	playback := NewPlayback(context.Background(), lib, func(_ context.Context, path string, level float64, _ func(error)) (Output, error) {
		if path != sharedPath {
			t.Fatalf("duplicate opened %q, want %q", path, sharedPath)
		}
		gain = level
		return Output{Stop: func() { stops++ }}, nil
	}, func() {})
	defer playback.Stop()

	if _, err := playback.PlayID(duplicate.ID); err != nil || gain != 0.35 {
		t.Fatalf("play duplicate: gain %v, err %v", gain, err)
	}
	if err := playback.Remove(sound.ID); err != nil {
		t.Fatal(err)
	}
	if stops != 0 || !playback.SoundState(duplicate.ID).HasPlayback {
		t.Fatalf("removing the original changed active playback: stops %d, active %v", stops, playback.State().HasPlayback)
	}
	if err := playback.Remove(duplicate.ID); err != nil {
		t.Fatal(err)
	}
	if stops != 1 || playback.State().HasPlayback {
		t.Fatalf("removing the active duplicate: stops %d, active %v", stops, playback.State().HasPlayback)
	}
}

func TestPlaybackRestartsOneButtonAndControlsAllRuns(t *testing.T) {
	p := NewPlayback(context.Background(), nil, nil, func() {})
	defer p.Stop()
	type outputState struct {
		paused   bool
		stopped  bool
		complete func(error)
	}
	start := func(id int) *outputState {
		t.Helper()
		state := &outputState{}
		if err := p.Start(library.Sound{ID: id}, func(done func(error)) (Output, error) {
			state.complete = done
			return Output{
				Stop:      func() { state.stopped = true },
				SetPaused: func(paused bool) error { state.paused = paused; return nil },
			}, nil
		}); err != nil {
			t.Fatal(err)
		}
		return state
	}

	first, second := start(1), start(2)
	restarted := start(1)
	first.complete(nil)
	if !first.stopped || second.stopped || restarted.stopped || len(p.Finished()) != 0 {
		t.Fatal("retrigger or stale completion disrupted another run")
	}
	if err := p.TogglePause(); err != nil || !second.paused || !restarted.paused || !p.State().Paused {
		t.Fatalf("pause all failed: %v", err)
	}
	if err := p.TogglePause(); err != nil || second.paused || restarted.paused || p.State().Paused {
		t.Fatalf("resume all failed: %v", err)
	}
	p.Stop()
	if !second.stopped || !restarted.stopped || p.State().HasPlayback {
		t.Fatal("stop all left a sound active")
	}
}
