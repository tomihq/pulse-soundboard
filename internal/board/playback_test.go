package board

import (
	"context"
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
	output := func(_ context.Context, path string, _ int, done func(error)) (func(), error) {
		completed = append(completed, done)
		return func() { stopped = append(stopped, path) }, nil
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
