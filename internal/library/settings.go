package library

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Settings struct {
	GlobalHotkeys bool   `json:"global_hotkeys"`
	InputBackend  string `json:"input_backend"`
	SortMode      string `json:"sort_mode"`
}

func DefaultSettings() Settings {
	return Settings{
		GlobalHotkeys: true,
		InputBackend:  "auto",
		SortMode:      "manual",
	}
}

func (s Settings) normalized() Settings {
	switch s.InputBackend {
	case "auto", "xinput2", "portal", "evdev", "rawinput", "registerhotkey":
	default:
		s.InputBackend = "auto"
	}
	switch s.SortMode {
	case "manual", "name", "recent", "oldest":
	default:
		s.SortMode = "manual"
	}
	return s
}

func (l *Library) LoadSettings() Settings {
	raw, err := os.ReadFile(filepath.Join(l.dir, "settings.json"))
	if err != nil {
		return DefaultSettings()
	}
	s := DefaultSettings()
	if err := json.Unmarshal(raw, &s); err != nil {
		return DefaultSettings()
	}
	return s.normalized()
}

func (l *Library) SaveSettings(s Settings) error {
	s = s.normalized()
	file, err := os.CreateTemp(l.dir, ".settings-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	enc := json.NewEncoder(file)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		file.Close()
		return err
	}
	if err := finishFile(file); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(l.dir, "settings.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
