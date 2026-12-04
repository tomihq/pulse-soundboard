// Package library models the sound collection and persists it in local files.
package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/jsonfile"
)

type Sound struct {
	ID      int    `json:"id"`
	AssetID int    `json:"asset_id,omitempty"`
	Name    string `json:"name"`
	Ext     string `json:"extension"`
	Key     string `json:"key,omitempty"`
	Volume  int    `json:"volume"`
	Region
}

type catalog struct {
	NextID       int      `json:"next_id"`
	Sounds       []Sound  `json:"sounds"`
	SortMode     SortMode `json:"sort_mode"`
	MasterVolume int      `json:"master_volume"`
}

type Library struct {
	dir  string
	data catalog
}

// ImportResult describes a batch that may have imported only some of its files.
type ImportResult struct {
	Sounds  []Sound
	Skipped int
	Err     error
}

// Open loads the catalog. The caller must hold the platform's exclusive library lock.
func Open(dir string) (*Library, error) {
	lib := &Library{dir: dir, data: catalog{NextID: 1, Sounds: []Sound{}, MasterVolume: MaxVolume}}
	if err := os.MkdirAll(filepath.Join(dir, "sounds"), 0700); err != nil {
		return nil, err
	}
	if err := jsonfile.Read(filepath.Join(dir, "library.json"), &lib.data); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read library: %w", err)
	}
	if lib.data.SortMode == "" {
		lib.data.SortMode = legacySortMode(dir)
	}
	lib.data.SortMode = lib.data.SortMode.normalized()
	if err := lib.data.validate(); err != nil {
		return nil, fmt.Errorf("read library: %w", err)
	}
	lib.data.SortMode.sort(lib.data.Sounds)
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
	return filepath.Join(l.SoundsDir(), strconv.Itoa(sound.assetID())+sound.Ext)
}

// AssetPath checks that a sound's imported copy is available for playback.
func (l *Library) AssetPath(sound Sound) (string, error) {
	path := l.Path(sound)
	_, err := os.Stat(path)
	return path, err
}

// Import copies the selected files into the library and applies the board's sort mode.
func (l *Library) Import(paths []string) ImportResult {
	var result ImportResult
	var failures []error
	for _, path := range paths {
		if path == "" {
			failures = append(failures, i18n.Msg("error_local_import"))
			continue
		}
		sound, err := l.Add(path)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", filepath.Base(path), err))
			continue
		}
		result.Sounds = append(result.Sounds, sound)
	}
	result.Skipped = len(failures)
	result.Err = errors.Join(failures...)
	return result
}

func (l *Library) Add(path string) (Sound, error) {
	base := filepath.Base(path)
	ext := strings.ToLower(filepath.Ext(base))
	sound := Sound{
		ID: l.data.NextID, Name: strings.TrimSpace(base[:len(base)-len(ext)]),
		Ext: ext, Volume: MaxVolume,
	}
	if err := sound.validate(); err != nil {
		return Sound{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Sound{}, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return Sound{}, i18n.Msg("error_empty_audio")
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

	if err := l.appendSound(sound); err != nil {
		return Sound{}, errors.Join(err, os.Remove(l.Path(sound)))
	}
	return sound, nil
}

// Duplicate creates a new sound that uses the same imported file.
func (l *Library) Duplicate(id int, lang i18n.Language) (Sound, error) {
	sound, found := l.Find(id)
	if !found {
		return Sound{}, fmt.Errorf("sound %d not found", id)
	}
	if _, err := l.AssetPath(sound); err != nil {
		return Sound{}, err
	}
	sound.AssetID = sound.assetID()
	sound.ID = l.data.NextID
	sound.Key = ""
	sound.Name = lang.Text("duplicate_name", sound.Name)
	if err := l.appendSound(sound); err != nil {
		return Sound{}, err
	}
	return sound, nil
}

func (l *Library) appendSound(sound Sound) error {
	next := l.data
	next.NextID++
	next.Sounds = append(slices.Clone(next.Sounds), sound)
	next.SortMode.sort(next.Sounds)
	return l.save(next)
}

func (l *Library) Update(sound Sound) error {
	_, err := l.update(sound)
	return err
}

// Rename changes a sound's display name while keeping its imported audio.
func (l *Library) Rename(id int, name string) (Sound, error) {
	sound, ok := l.Find(id)
	if !ok {
		return Sound{}, fmt.Errorf("sound %d not found", id)
	}
	sound.Name = strings.TrimSpace(name)
	return l.update(sound)
}

// EditSound saves the editable clip metadata in one catalog update.
func (l *Library) EditSound(id int, name string, volume int) (Sound, error) {
	sound, ok := l.Find(id)
	if !ok {
		return Sound{}, fmt.Errorf("sound %d not found", id)
	}
	sound.Name = strings.TrimSpace(name)
	sound.Volume = volume
	return l.update(sound)
}

// AssignShortcut assigns or clears a key and returns the updated sound.
func (l *Library) AssignShortcut(id int, key string) (Sound, error) {
	sound, ok := l.Find(id)
	if !ok {
		return Sound{}, fmt.Errorf("sound %d not found", id)
	}
	sound.Key = key
	return l.update(sound)
}

func (l *Library) update(sound Sound) (Sound, error) {
	key := NormalizeKey(sound.Key)
	if sound.Key != "" && key == "" {
		return Sound{}, i18n.Msg("error_shortcut_unsupported")
	}
	sound.Key = key
	next := l.data
	index := slices.IndexFunc(next.Sounds, func(s Sound) bool { return s.ID == sound.ID })
	if index < 0 {
		return Sound{}, fmt.Errorf("sound %d not found", sound.ID)
	}
	current := next.Sounds[index]
	if current.Ext != sound.Ext || current.AssetID != sound.AssetID {
		return Sound{}, fmt.Errorf("cannot change the imported file of sound %d", sound.ID)
	}
	next.Sounds = slices.Clone(next.Sounds)
	next.Sounds[index] = sound
	if next.SortMode == SortName && l.data.Sounds[index].Name != sound.Name {
		next.SortMode.sort(next.Sounds)
	}
	if err := l.save(next); err != nil {
		if conflict, ok := err.(*ShortcutConflict); ok && conflict.AssignedTo.ID == sound.ID {
			conflict.AssignedTo = conflict.other
		}
		return Sound{}, err
	}
	return sound, nil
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
	if target != idx {
		item := sounds[idx]
		sounds = slices.Delete(sounds, idx, idx+1)
		sounds = slices.Insert(sounds, target, item)
	} else if l.data.SortMode == SortManual {
		return nil
	}
	next := l.data
	next.Sounds, next.SortMode = sounds, SortManual
	return l.save(next)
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
	catalog := l.data
	catalog.Sounds, catalog.SortMode = next, SortManual
	return l.save(catalog)
}

func (l *Library) Remove(id int) error {
	old, found := l.Find(id)
	if !found {
		return fmt.Errorf("sound %d not found", id)
	}
	sounds := slices.DeleteFunc(slices.Clone(l.data.Sounds), func(s Sound) bool { return s.ID == id })
	next := l.data
	next.Sounds = sounds
	if err := l.save(next); err != nil {
		return err
	}
	assetID := old.assetID()
	if slices.ContainsFunc(next.Sounds, func(sound Sound) bool { return sound.assetID() == assetID }) {
		return nil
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
	if err := jsonfile.Write(filepath.Join(l.dir, "library.json"), next); err != nil {
		return err
	}
	l.data = next
	return nil
}

func finishFile(file *os.File) error {
	return errors.Join(file.Sync(), file.Close())
}

func (c catalog) validate() error {
	if err := validateVolume(c.MasterVolume); err != nil {
		return fmt.Errorf("master volume: %w", err)
	}
	if c.NextID < 1 {
		return errors.New("invalid next sound ID")
	}
	ids := make(map[int]bool)
	assets := make(map[int]string)
	keys := make(map[string]Sound)
	for _, sound := range c.Sounds {
		if err := sound.validate(); err != nil {
			return err
		}
		if ids[sound.ID] || sound.ID >= c.NextID {
			return fmt.Errorf("invalid or duplicate sound ID %d", sound.ID)
		}
		ids[sound.ID] = true
		assetID := sound.assetID()
		if ext, found := assets[assetID]; found && ext != sound.Ext {
			return fmt.Errorf("conflicting extensions for audio asset %d", assetID)
		}
		assets[assetID] = sound.Ext
		if sound.Key != "" {
			if other, exists := keys[sound.Key]; exists {
				return &ShortcutConflict{Key: sound.Key, AssignedTo: other, other: sound}
			}
			keys[sound.Key] = sound
		}
	}
	return nil
}

type ShortcutConflict struct {
	Key        string
	AssignedTo Sound
	other      Sound
}

func (e *ShortcutConflict) Error() string {
	return fmt.Sprintf("key %q is already assigned", e.Key)
}

var audioExtensions = []string{".wav", ".mp3", ".ogg"}

func AudioExtensions() []string { return slices.Clone(audioExtensions) }

// Older catalogs name the audio file after the sound itself.
func (s Sound) assetID() int {
	if s.AssetID == 0 {
		return s.ID
	}
	return s.AssetID
}

func (s Sound) validate() error {
	if s.ID < 1 || strings.TrimSpace(s.Name) == "" || strings.ContainsFunc(s.Name, unicode.IsControl) {
		return i18n.Msg("error_sound_name")
	}
	if s.AssetID < 0 || s.AssetID > s.ID {
		return fmt.Errorf("invalid audio asset ID %d for sound %d", s.AssetID, s.ID)
	}
	if !slices.Contains(audioExtensions, s.Ext) {
		return fmt.Errorf("unsupported audio extension %q", s.Ext)
	}
	if s.Key != "" && !ValidKey(s.Key) {
		return i18n.Msg("error_shortcut_unsupported")
	}
	if s.Region != (Region{}) {
		if _, err := s.Region.Bounds(2147483647); err != nil {
			return err
		}
	}
	return validateVolume(s.Volume)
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
