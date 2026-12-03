package boardview

import (
	"errors"
	"fmt"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

type SortOption struct {
	Mode  library.SortMode
	Label string
}

func SortOptions() []SortOption {
	return []SortOption{
		{library.SortManual, "Manual"},
		{library.SortName, "Nombre (A–Z)"},
		{library.SortRecent, "Más recientes primero"},
		{library.SortOldest, "Más antiguos primero"},
	}
}

func AudioFilterLabel() string {
	extensions := library.AudioExtensions()
	names := make([]string, 0, len(extensions))
	for _, ext := range extensions {
		names = append(names, strings.ToUpper(ext[1:]))
	}
	return "Audio (" + strings.Join(names, ", ") + ")"
}

func ImportMessage(result library.ImportResult) string {
	count := len(result.Sounds)
	switch {
	case count == 0:
		return "No se pudo importar audio"
	case result.Skipped > 0:
		return fmt.Sprintf("Importados %d, omitidos %d", count, result.Skipped)
	case count == 1:
		return "Importado: " + result.Sounds[0].Name
	default:
		return fmt.Sprintf("Importados %d audios", count)
	}
}

func ShortcutError(err error) string {
	var conflict *library.ShortcutConflict
	if errors.As(err, &conflict) {
		return fmt.Sprintf("El atajo %s ya está asignado a %s", library.FormatKey(conflict.Key), conflict.AssignedTo.Name)
	}
	return Message("No se pudo guardar la tecla", err)
}

func ShortcutMessage(sound library.Sound) string {
	if sound.Key == "" {
		return "Atajo quitado de " + sound.Name
	}
	return fmt.Sprintf("Atajo %s asignado a %s", library.FormatKey(sound.Key), sound.Name)
}

func Message(message string, err error) string {
	if err != nil {
		return message + ": " + err.Error()
	}
	return message
}

func PlayMessage(sound library.Sound, err error) string {
	if err != nil {
		return "No se pudo reproducir"
	}
	return "Reproduciendo: " + sound.Name
}

func FinishMessage(sound library.Sound, err error) string {
	if err != nil {
		return "Falló la reproducción de " + sound.Name
	}
	return "Listo"
}
