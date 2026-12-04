//go:build linux || windows

package input

import (
	"encoding/json"
	"path/filepath"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/jsonfile"
)

type Settings struct {
	Language      i18n.Language `json:"language"`
	GlobalHotkeys bool          `json:"global_hotkeys"`
	InputBackend  string        `json:"input_backend"`
}

type settingsFile struct {
	Settings
	// Keep the old order preference available until the catalog records it.
	LegacySortMode json.RawMessage `json:"sort_mode,omitempty"`
}

func LoadSettings(dir string) Settings {
	defaults := Settings{GlobalHotkeys: true, InputBackend: "auto", Language: i18n.English}
	file := settingsFile{Settings: defaults}
	if err := jsonfile.Read(filepath.Join(dir, "settings.json"), &file); err != nil {
		return defaults
	}
	if !file.Language.Valid() {
		file.Language = defaults.Language
	}
	for _, backend := range AvailableBackends() {
		if file.InputBackend == backend.ID {
			return file.Settings
		}
	}
	file.InputBackend = defaults.InputBackend
	return file.Settings
}

func (s Settings) Save(dir string) error {
	path := filepath.Join(dir, "settings.json")
	var file settingsFile
	_ = jsonfile.Read(path, &file)
	file.Settings = s
	return jsonfile.Write(path, file)
}
