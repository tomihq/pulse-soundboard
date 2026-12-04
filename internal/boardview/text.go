package boardview

import (
	"errors"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

type SortOption struct {
	Mode  library.SortMode
	Label string
}

func SortOptions(lang i18n.Language) []SortOption {
	return []SortOption{
		{library.SortManual, lang.Text("sort_manual")},
		{library.SortName, lang.Text("sort_name")},
		{library.SortRecent, lang.Text("sort_recent")},
		{library.SortOldest, lang.Text("sort_oldest")},
	}
}

func AudioFilterLabel(lang i18n.Language) string {
	extensions := library.AudioExtensions()
	names := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		names = append(names, strings.ToUpper(ext[1:]))
	}
	return lang.Text("audio_filter", strings.Join(names, ", "))
}

func ImportMessage(result library.ImportResult) i18n.Message {
	count := len(result.Sounds)
	switch {
	case count == 0:
		return i18n.Msg("import_failed")
	case result.Skipped > 0:
		return i18n.Msg("import_skipped", count, result.Skipped)
	case count == 1:
		return i18n.Msg("imported_sound", result.Sounds[0].Name)
	default:
		return i18n.Msg("imported_sounds", count)
	}
}

func ShortcutError(lang i18n.Language, err error) string {
	var conflict *library.ShortcutConflict
	if errors.As(err, &conflict) {
		return lang.Text("shortcut_conflict", library.FormatKey(conflict.Key), conflict.AssignedTo.Name)
	}
	return Status{Message: i18n.Msg("shortcut_save_failed"), Err: err}.Text(lang)
}

func ShortcutMessage(sound library.Sound) i18n.Message {
	if sound.Key == "" {
		return i18n.Msg("shortcut_removed", sound.Name)
	}
	return i18n.Msg("shortcut_assigned", library.FormatKey(sound.Key), sound.Name)
}

type Status struct {
	Message i18n.Message
	Err     error
}

func (s Status) Text(lang i18n.Language) string {
	message := s.Message.Text(lang)
	if s.Err != nil {
		return message + ": " + lang.ErrorText(s.Err)
	}
	return message
}

func PlayMessage(sound library.Sound, err error) i18n.Message {
	if err != nil {
		return i18n.Msg("play_failed")
	}
	return i18n.Msg("playing_sound", sound.Name)
}

func FinishMessage(sound library.Sound, err error) i18n.Message {
	if err != nil {
		return i18n.Msg("finish_failed", sound.Name)
	}
	return i18n.Msg("ready")
}
