package boardview

import (
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

func TestTransportReflectsPlaybackState(t *testing.T) {
	tests := []struct {
		name  string
		state board.PlaybackState
		want  PlaybackControls
	}{
		{"idle", board.PlaybackState{}, PlaybackControls{PauseLabel: "Pause"}},
		{"playing", board.PlaybackState{HasPlayback: true, CanPause: true},
			PlaybackControls{Badge: "Playing", PauseLabel: "Pause", PauseEnabled: true, StopEnabled: true}},
		{"paused", board.PlaybackState{HasPlayback: true, CanPause: true, Paused: true},
			PlaybackControls{Badge: "Paused", PauseLabel: "Resume", PauseEnabled: true, StopEnabled: true}},
		{"without pause", board.PlaybackState{HasPlayback: true},
			PlaybackControls{Badge: "Playing", PauseLabel: "Pause", StopEnabled: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := Transport(i18n.English, test.state); got != test.want {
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
		for _, item := range ClipMenu(i18n.English, position.index, position.count) {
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
