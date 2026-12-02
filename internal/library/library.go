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
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Ext    string `json:"extension"`
	Key    string `json:"key,omitempty"`
	Volume int    `json:"volume"`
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
	key = strings.ToLower(key)
	for _, sound := range l.data.Sounds {
		if key != "" && sound.Key == key {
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
		return errors.New("use one letter a–z or digit 0–9")
	}
	if s.Volume < 0 || s.Volume > 100 {
		return errors.New("volume must be between 0 and 100")
	}
	return nil
}

func ValidKey(key string) bool {
	return len(key) == 1 && ((key[0] >= 'a' && key[0] <= 'z') || (key[0] >= '0' && key[0] <= '9'))
}
