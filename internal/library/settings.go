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
	MasterVolume  int    `json:"master_volume"`
	PlaybackMode  string `json:"playback_mode"`
	StopHotkey    string `json:"stop_hotkey,omitempty"`
	Limiter       bool   `json:"limiter"`
	MaxSounds     int    `json:"max_sounds"`
}

func DefaultSettings() Settings {
	return Settings{
		GlobalHotkeys: true,
		InputBackend:  "auto",
		SortMode:      "manual",
		MasterVolume:  100,
		PlaybackMode:  "interrupt",
		StopHotkey:    "ctrl+shift+space",
		Limiter:       true,
		MaxSounds:     8,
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
	switch s.PlaybackMode {
	case "interrupt", "overlap", "ignore", "queue":
	default:
		s.PlaybackMode = "interrupt"
	}
	if s.MasterVolume < 0 {
		s.MasterVolume = 0
	} else if s.MasterVolume > 100 {
		s.MasterVolume = 100
	}
	if s.MaxSounds < 1 {
		s.MaxSounds = 1
	} else if s.MaxSounds > 32 {
		s.MaxSounds = 32
	}
	s.StopHotkey = NormalizeKey(s.StopHotkey)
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
