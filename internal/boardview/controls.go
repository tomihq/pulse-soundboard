package boardview

import (
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

type ClipAction int

const (
	EditClip ClipAction = iota + 1
	BindClip
	DuplicateClip
	MoveClipEarlier
	MoveClipLater
	RemoveClip
)

type MenuItem struct {
	Action  ClipAction
	Label   string
	Enabled bool
}

func ClipMenu(lang i18n.Language, index, count int) []MenuItem {
	return []MenuItem{
		{EditClip, lang.Text("edit_sound_menu"), true},
		{BindClip, lang.Text("bind_shortcut_menu"), true},
		{DuplicateClip, lang.Text("duplicate"), true},
		{MoveClipEarlier, lang.Text("move_earlier"), index > 0},
		{MoveClipLater, lang.Text("move_later"), index+1 < count},
		{RemoveClip, lang.Text("remove_sound"), true},
	}
}

func DuplicateMessage(sound library.Sound, err error) i18n.Message {
	if err != nil {
		return i18n.Msg("duplicate_failed")
	}
	return i18n.Msg("duplicate_success", sound.Name)
}

func (a ClipAction) Direction() int {
	switch a {
	case MoveClipEarlier:
		return -1
	case MoveClipLater:
		return 1
	default:
		return 0
	}
}

type PlaybackControls struct {
	Badge        string
	PauseLabel   string
	PauseEnabled bool
	StopEnabled  bool
}

func Transport(lang i18n.Language, state board.PlaybackState) PlaybackControls {
	controls := PlaybackControls{PauseLabel: lang.Text("pause")}
	if !state.HasPlayback {
		return controls
	}
	controls.StopEnabled = true
	controls.PauseEnabled = state.CanPause
	controls.Badge = PlaybackBadge(lang, state.Paused)
	if state.Paused {
		controls.PauseLabel = lang.Text("resume")
	}
	return controls
}

func PlaybackBadge(lang i18n.Language, paused bool) string {
	if paused {
		return lang.Text("badge_paused")
	}
	return lang.Text("badge_playing")
}

func PauseMessage(state board.PlaybackState, err error) i18n.Message {
	if err != nil {
		return i18n.Msg("pause_failed")
	}
	if state.Paused {
		return i18n.Msg("playback_paused")
	}
	return i18n.Msg("playback_resumed")
}

func EditorDetails(sound library.Sound) string {
	return strings.ToUpper(strings.TrimPrefix(sound.Ext, "."))
}
