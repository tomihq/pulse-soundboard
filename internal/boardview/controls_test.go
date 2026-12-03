package boardview

import (
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/board"
)

func TestTransportReflectsPlaybackState(t *testing.T) {
	tests := []struct {
		name  string
		state board.PlaybackState
		want  PlaybackControls
	}{
		{"idle", board.PlaybackState{}, PlaybackControls{PauseLabel: "Pausar"}},
		{"playing", board.PlaybackState{ActiveID: 4, CanPause: true},
			PlaybackControls{ActiveID: 4, Badge: "En reproducción", PauseLabel: "Pausar", PauseEnabled: true, StopEnabled: true}},
		{"paused", board.PlaybackState{ActiveID: 4, CanPause: true, Paused: true},
			PlaybackControls{ActiveID: 4, Badge: "En pausa", PauseLabel: "Reanudar", PauseEnabled: true, StopEnabled: true}},
		{"without pause", board.PlaybackState{ActiveID: 4},
			PlaybackControls{ActiveID: 4, Badge: "En reproducción", PauseLabel: "Pausar", StopEnabled: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Transport(test.state); got != test.want {
				t.Fatalf("controls = %+v, want %+v", got, test.want)
			}
		})
	}
}

func TestClipMenuAtEachPosition(t *testing.T) {
	for _, position := range []struct {
		index, count   int
		earlier, later bool
	}{
		{0, 1, false, false},
		{0, 3, false, true},
		{1, 3, true, true},
		{2, 3, true, false},
	} {
		expected := map[ClipAction]bool{
			EditClip: true, BindClip: true, DuplicateClip: true, RemoveClip: true,
			MoveClipEarlier: position.earlier, MoveClipLater: position.later,
		}
		for _, item := range ClipMenu(position.index, position.count) {
			if enabled, found := expected[item.Action]; !found || enabled != item.Enabled || item.Label == "" {
				t.Fatalf("item for clip %d of %d = %+v", position.index+1, position.count, item)
			}
			delete(expected, item.Action)
		}
		if len(expected) != 0 {
			t.Fatalf("missing actions: %v", expected)
		}
	}
	if MoveClipEarlier.Direction() != -1 || MoveClipLater.Direction() != 1 || EditClip.Direction() != 0 {
		t.Fatal("unexpected move direction")
	}
}
