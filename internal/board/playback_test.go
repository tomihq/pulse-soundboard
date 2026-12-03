package board

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func TestPlaybackReplacesRunsAndStopsRemovedSound(t *testing.T) {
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
	output := func(_ context.Context, path string, _ int, done func(error)) (Output, error) {
		completed = append(completed, done)
		return Output{Stop: func() { stopped = append(stopped, path) }}, nil
	}
	player := NewPlayback(context.Background(), lib, output, func() {})
	defer player.Stop()
	if _, err := player.PlayID(first.ID); err != nil {
		t.Fatal(err)
	}
	completed[0](nil)
	if _, found, err := player.PlayShortcut("F9"); !found || err != nil {
		t.Fatalf("play by shortcut: found = %v, err = %v", found, err)
	}
	if _, _, finished := player.Finished(); finished || player.ActiveID() != second.ID {
		t.Fatal("completion from the replaced sound ended its replacement")
	}
	if len(stopped) != 1 || stopped[0] != lib.Path(first) {
		t.Fatalf("after triggering replacement, stopped = %v", stopped)
	}
	if err := player.Remove(second.ID); err != nil {
		t.Fatal(err)
	}
	if len(stopped) != 2 || stopped[1] != lib.Path(second) || player.ActiveID() != 0 {
		t.Fatalf("after removing the active sound, stopped = %v, active = %d", stopped, player.ActiveID())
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
	if got := player.State(); got != (PlaybackState{ActiveID: sound.ID, CanPause: true}) {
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
	if _, _, finished := player.Finished(); !stopped || finished || player.State() != (PlaybackState{}) {
		t.Fatalf("stopping a paused run = stopped %v, finished %v, state %+v", stopped, finished, player.State())
	}
}
