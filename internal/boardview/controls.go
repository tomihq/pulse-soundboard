package boardview

import (
	"fmt"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

type ClipAction int

const (
	EditClip ClipAction = iota + 1
	BindClip
	MoveClipEarlier
	MoveClipLater
	RemoveClip
)

type MenuItem struct {
	Action  ClipAction
	Label   string
	Enabled bool
}

func ClipMenu(index, count int) []MenuItem {
	return []MenuItem{
		{EditClip, "Editar sonido…", true},
		{BindClip, "Asignar atajo…", true},
		{MoveClipEarlier, "Mover antes", index > 0},
		{MoveClipLater, "Mover después", index+1 < count},
		{RemoveClip, "Eliminar sonido", true},
	}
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
	ActiveID     int
	Badge        string
	PauseLabel   string
	PauseEnabled bool
	StopEnabled  bool
}

func Transport(state board.PlaybackState) PlaybackControls {
	controls := PlaybackControls{ActiveID: state.ActiveID, PauseLabel: "Pausar"}
	if state.ActiveID == 0 {
		return controls
	}
	controls.StopEnabled = true
	controls.PauseEnabled = state.CanPause
	controls.Badge = "En reproducción"
	if state.Paused {
		controls.Badge = "En pausa"
		controls.PauseLabel = "Reanudar"
	}
	return controls
}

func VolumeLabel(sound library.Sound) string {
	return fmt.Sprintf("%d%%", sound.Volume)
}

func PauseMessage(state board.PlaybackState, err error) string {
	if err != nil {
		return "No se pudo cambiar la pausa"
	}
	if state.Paused {
		return "Reproducción en pausa"
	}
	return "Reproducción reanudada"
}

func EditorDetails(sound library.Sound) string {
	return fmt.Sprintf("%s  ·  Volumen del clip %s", strings.ToUpper(strings.TrimPrefix(sound.Ext, ".")), VolumeLabel(sound))
}

const PlaybackPolicy = "Interrumpir el sonido anterior"
