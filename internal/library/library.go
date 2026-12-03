// Package library models the sound collection and persists it in local files.
package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

type Sound struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Ext          string `json:"extension"`
	Key          string `json:"key,omitempty"`
	Volume       int    `json:"volume"`
	StartMs      int    `json:"start_ms,omitempty"`
	EndMs        int    `json:"end_ms,omitempty"`
	FadeInMs     int    `json:"fade_in_ms,omitempty"`
	FadeOutMs    int    `json:"fade_out_ms,omitempty"`
	Loop         bool   `json:"loop,omitempty"`
	PlaybackMode string `json:"playback_mode,omitempty"`
}

func EffectiveVolume(master, clip int) int {
	if master < 0 {
		master = 0
	} else if master > 100 {
		master = 100
	}
	if clip < 0 {
		clip = 0
	} else if clip > 100 {
		clip = 100
	}
	return (master * clip) / 100
}

type catalog struct {
	NextID int     `json:"next_id"`
	Sounds []Sound `json:"sounds"`
}

type Library struct {
	dir  string
	data catalog
}

// Open loads the catalog. The caller must hold the platform's exclusive library lock.
func Open(dir string) (*Library, error) {
	lib := &Library{dir: dir, data: catalog{NextID: 1, Sounds: []Sound{}}}
	if err := os.MkdirAll(filepath.Join(dir, "sounds"), 0700); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "library.json"))
	if errors.Is(err, os.ErrNotExist) {
		return lib, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &lib.data); err != nil {
		return nil, fmt.Errorf("read library: %w", err)
	}
	if err := lib.data.validate(); err != nil {
		return nil, fmt.Errorf("read library: %w", err)
	}
	return lib, nil
}

func (l *Library) Dir() string {
	return l.dir
}

func (l *Library) SoundsDir() string {
	return filepath.Join(l.dir, "sounds")
}

func (l *Library) Sounds() []Sound {
	return slices.Clone(l.data.Sounds)
}

func (l *Library) Find(id int) (Sound, bool) {
	for _, sound := range l.data.Sounds {
		if sound.ID == id {
			return sound, true
		}
	}
	return Sound{}, false
}

func (l *Library) ByKey(key string) (Sound, bool) {
	key = NormalizeKey(key)
	if key == "" {
		return Sound{}, false
	}
	for _, sound := range l.data.Sounds {
		if sound.Key == key {
			return sound, true
		}
	}
	return Sound{}, false
}

func (l *Library) Path(sound Sound) string {
	return filepath.Join(l.dir, "sounds", strconv.Itoa(sound.ID)+sound.Ext)
}

func (l *Library) Add(path string) (Sound, error) {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	sound := Sound{
		ID: l.data.NextID, Name: strings.TrimSpace(base[:len(base)-len(ext)]),
		Ext: ext, Volume: 100,
	}
	if err := sound.validate(); err != nil {
		return Sound{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Sound{}, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return Sound{}, errors.New("expected a nonempty audio file")
	}
	src, err := os.Open(path)
	if err != nil {
		return Sound{}, err
	}
	defer src.Close()

	dst, err := os.CreateTemp(filepath.Join(l.dir, "sounds"), ".import-")
	if err != nil {
		return Sound{}, err
	}
	defer os.Remove(dst.Name())
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return Sound{}, err
	}
	if err := finishFile(dst); err != nil {
		return Sound{}, err
	}
	if err := os.Rename(dst.Name(), l.Path(sound)); err != nil {
		return Sound{}, err
	}

	sounds := append(slices.Clone(l.data.Sounds), sound)
	if err := l.save(catalog{NextID: sound.ID + 1, Sounds: sounds}); err != nil {
		return Sound{}, errors.Join(err, os.Remove(l.Path(sound)))
	}
	return sound, nil
}

func (l *Library) Update(sound Sound) error {
	sound.Key = NormalizeKey(sound.Key)
	if err := sound.validate(); err != nil {
		return err
	}
	sounds := slices.Clone(l.data.Sounds)
	index := slices.IndexFunc(sounds, func(s Sound) bool { return s.ID == sound.ID })
	if index < 0 || sounds[index].Ext != sound.Ext {
		return fmt.Errorf("sound %d not found", sound.ID)
	}
	sounds[index] = sound
	return l.save(catalog{NextID: l.data.NextID, Sounds: sounds})
}

func (l *Library) Move(id, delta int) error {
	sounds := slices.Clone(l.data.Sounds)
	idx := slices.IndexFunc(sounds, func(s Sound) bool { return s.ID == id })
	if idx < 0 {
		return fmt.Errorf("sound %d not found", id)
	}
	target := idx + delta
	if target < 0 {
		target = 0
	}
	if target >= len(sounds) {
		target = len(sounds) - 1
	}
	if target == idx {
		return nil
	}
	item := sounds[idx]
	sounds = slices.Delete(sounds, idx, idx+1)
	sounds = slices.Insert(sounds, target, item)
	return l.save(catalog{NextID: l.data.NextID, Sounds: sounds})
}

func (l *Library) Reorder(ids []int) error {
	if len(ids) != len(l.data.Sounds) {
		return errors.New("reorder: sound count mismatch")
	}
	byID := make(map[int]Sound, len(l.data.Sounds))
	for _, s := range l.data.Sounds {
		byID[s.ID] = s
	}
	next := make([]Sound, 0, len(ids))
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		s, ok := byID[id]
		if !ok || seen[id] {
			return fmt.Errorf("reorder: invalid sound id %d", id)
		}
		seen[id] = true
		next = append(next, s)
	}
	return l.save(catalog{NextID: l.data.NextID, Sounds: next})
}

func (l *Library) SortBy(mode string) error {
	sounds := slices.Clone(l.data.Sounds)
	switch mode {
	case "name":
		slices.SortStableFunc(sounds, func(a, b Sound) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
	case "recent":
		slices.SortStableFunc(sounds, func(a, b Sound) int {
			return b.ID - a.ID
		})
	case "oldest":
		slices.SortStableFunc(sounds, func(a, b Sound) int {
			return a.ID - b.ID
		})
	case "manual":
		return nil
	default:
		return fmt.Errorf("unknown sort mode %q", mode)
	}
	return l.save(catalog{NextID: l.data.NextID, Sounds: sounds})
}

func (l *Library) Remove(id int) error {
	old, found := l.Find(id)
	if !found {
		return fmt.Errorf("sound %d not found", id)
	}
	sounds := slices.DeleteFunc(slices.Clone(l.data.Sounds), func(s Sound) bool { return s.ID == id })
	if err := l.save(catalog{NextID: l.data.NextID, Sounds: sounds}); err != nil {
		return err
	}
	if err := os.Remove(l.Path(old)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("sound removed from library, but could not delete its copy: %w", err)
	}
	return nil
}

func (l *Library) save(next catalog) error {
	if err := next.validate(); err != nil {
		return err
	}
	file, err := os.CreateTemp(l.dir, ".library-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(next); err != nil {
		file.Close()
		return err
	}
	if err := finishFile(file); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), filepath.Join(l.dir, "library.json")); err != nil {
		return err
	}
	l.data = next
	return nil
}

func finishFile(file *os.File) error {
	return errors.Join(file.Sync(), file.Close())
}

func (c catalog) validate() error {
	if c.NextID < 1 {
		return errors.New("invalid next sound ID")
	}
	ids := make(map[int]bool)
	keys := make(map[string]bool)
	for _, sound := range c.Sounds {
		if err := sound.validate(); err != nil {
			return err
		}
		if ids[sound.ID] || sound.ID >= c.NextID {
			return fmt.Errorf("invalid or duplicate sound ID %d", sound.ID)
		}
		ids[sound.ID] = true
		if sound.Key != "" {
			if keys[sound.Key] {
				return fmt.Errorf("key %q is already assigned", sound.Key)
			}
			keys[sound.Key] = true
		}
	}
	return nil
}

func (s Sound) validate() error {
	if s.ID < 1 || strings.TrimSpace(s.Name) == "" || strings.ContainsFunc(s.Name, unicode.IsControl) {
		return errors.New("provide a sound name without control characters")
	}
	switch s.Ext {
	case ".wav", ".mp3", ".ogg":
	default:
		return errors.New("choose a WAV, MP3 or OGG file")
	}
	if s.Key != "" && !ValidKey(s.Key) {
		return errors.New("tecla o combinación no soportada")
	}
	if s.Volume < 0 || s.Volume > 100 {
		return errors.New("volume must be between 0 and 100")
	}
	if s.StartMs < 0 || s.EndMs < 0 || (s.EndMs > 0 && s.EndMs <= s.StartMs) {
		return errors.New("el punto de fin debe ser mayor al de inicio")
	}
	if s.FadeInMs < 0 || s.FadeOutMs < 0 {
		return errors.New("fade in/out no puede ser negativo")
	}
	if s.PlaybackMode != "" {
		switch s.PlaybackMode {
		case "overlap", "interrupt", "ignore", "queue":
		default:
			return errors.New("invalid per-sound playback behavior")
		}
	}
	return nil
}

// NormalizeKey canonicalizes a shortcut string such as "Ctrl+F9" -> "ctrl+f9".
func NormalizeKey(raw string) string {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return ""
	}
	parts := strings.Split(raw, "+")
	var ctrl, alt, shift, sup bool
	var base string
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return ""
		}
		if i < len(parts)-1 {
			switch p {
			case "ctrl", "control":
				ctrl = true
			case "alt":
				alt = true
			case "shift":
				shift = true
			case "super", "win", "meta":
				sup = true
			default:
				return ""
			}
		} else {
			base = p
		}
	}
	if !validBaseKey(base) {
		return ""
	}
	var out []string
	if ctrl {
		out = append(out, "ctrl")
	}
	if alt {
		out = append(out, "alt")
	}
	if shift {
		out = append(out, "shift")
	}
	if sup {
		out = append(out, "super")
	}
	out = append(out, base)
	return strings.Join(out, "+")
}

func ValidKey(key string) bool {
	if key == "" {
		return false
	}
	return NormalizeKey(key) == key
}

// FormatKey formats a canonical shortcut for UI display (e.g. "kp_1" -> "NUM 1", "ctrl+k" -> "Ctrl + K").
func FormatKey(key string) string {
	key = NormalizeKey(key)
	if key == "" {
		return ""
	}
	parts := strings.Split(key, "+")
	for i, p := range parts {
		switch p {
		case "ctrl":
			parts[i] = "Ctrl"
		case "alt":
			parts[i] = "Alt"
		case "shift":
			parts[i] = "Shift"
		case "super":
			parts[i] = "Super"
		case "kp_enter":
			parts[i] = "NUM Enter"
		case "kp_add":
			parts[i] = "NUM +"
		case "kp_sub":
			parts[i] = "NUM -"
		case "kp_mul":
			parts[i] = "NUM *"
		case "kp_div":
			parts[i] = "NUM /"
		case "kp_dec":
			parts[i] = "NUM ."
		case "space":
			parts[i] = "Space"
		case "pageup":
			parts[i] = "PgUp"
		case "pagedown":
			parts[i] = "PgDn"
		default:
			if strings.HasPrefix(p, "kp_") && len(p) == 4 {
				parts[i] = "NUM " + strings.ToUpper(p[3:])
			} else {
				parts[i] = strings.ToUpper(p)
			}
		}
	}
	return strings.Join(parts, " + ")
}

func validBaseKey(base string) bool {
	if len(base) == 1 {
		c := base[0]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			return true
		}
		switch c {
		case '-', '=', '[', ']', ';', '\'', ',', '.', '/', '\\', '`':
			return true
		}
		return false
	}
	switch base {
	case "f1", "f2", "f3", "f4", "f5", "f6", "f7", "f8", "f9", "f10", "f11", "f12",
		"kp_0", "kp_1", "kp_2", "kp_3", "kp_4", "kp_5", "kp_6", "kp_7", "kp_8", "kp_9",
		"kp_enter", "kp_add", "kp_sub", "kp_mul", "kp_div", "kp_dec",
		"space", "tab", "insert", "delete", "home", "end", "pageup", "pagedown",
		"up", "down", "left", "right":
		return true
	}
	return false
}
