package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLibraryPersistsEditsAndKeepsOriginalWhenRemoving(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(t.TempDir(), "Original Clip.WAV")
	if err := os.WriteFile(source, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	first, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	first.Name, first.Key, first.Volume, first.PlaybackMode = "Nueva alerta", "j", 70, "overlap"
	if err := lib.Update(first); err != nil {
		t.Fatal(err)
	}
	second.Key = first.Key
	if err := lib.Update(second); err == nil {
		t.Fatal("duplicate shortcut was accepted")
	}
	if unchanged, _ := lib.Find(second.ID); unchanged.Key != "" {
		t.Fatal("failed assignment changed the library")
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reopened.ByKey("J"); !ok || got != first {
		t.Fatalf("reopened sound = %+v, found = %v", got, ok)
	}
	if err := reopened.Remove(first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(reopened.Path(first)); !os.IsNotExist(err) {
		t.Fatalf("import copy should be absent after removal: %v", err)
	}
	if original, err := os.ReadFile(source); err != nil || string(original) != "fixture" {
		t.Fatalf("original file changed: %q, %v", original, err)
	}
	third, err := reopened.Add(source)
	if err != nil || third.ID <= second.ID {
		t.Fatalf("ID was reused: %+v, %v", third, err)
	}

	// Test extended shortcuts (F-keys, numpad, modifiers) and Move/Reorder/Settings.
	second.Key = "Ctrl+F9"
	if err := reopened.Update(second); err != nil {
		t.Fatalf("extended shortcut rejected: %v", err)
	}
	if got, ok := reopened.ByKey("ctrl+f9"); !ok || got.ID != second.ID {
		t.Fatalf("ByKey(ctrl+f9) = %+v, %v", got, ok)
	}
	if FormatKey("kp_1") != "NUM 1" || FormatKey("ctrl+k") != "Ctrl + K" {
		t.Fatalf("unexpected FormatKey output: %q %q", FormatKey("kp_1"), FormatKey("ctrl+k"))
	}

	if err := reopened.Move(third.ID, -1); err != nil {
		t.Fatalf("Move failed: %v", err)
	}
	sounds := reopened.Sounds()
	if len(sounds) != 2 || sounds[0].ID != third.ID {
		t.Fatalf("unexpected order after Move: %+v", sounds)
	}

	s := reopened.LoadSettings()
	s.InputBackend = "portal"
	s.SortMode = "name"
	s.MasterVolume = 80
	s.PlaybackMode = "queue"
	s.StopHotkey = "Ctrl+Shift+Space"
	s.Limiter = false
	s.MaxSounds = 12
	if err := reopened.SaveSettings(s); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	if got := reopened.LoadSettings(); got.InputBackend != "portal" || got.SortMode != "name" ||
		got.MasterVolume != 80 || got.PlaybackMode != "queue" || got.StopHotkey != "ctrl+shift+space" ||
		got.Limiter || got.MaxSounds != 12 {
		t.Fatalf("loaded settings mismatch: %+v", got)
	}
}

func TestEffectiveVolumeCombinesMasterAndClip(t *testing.T) {
	for _, test := range []struct {
		master, clip, want int
	}{
		{80, 100, 80},
		{80, 35, 28},
		{80, 85, 68},
		{-1, 100, 0},
		{100, 101, 100},
	} {
		if got := EffectiveVolume(test.master, test.clip); got != test.want {
			t.Errorf("EffectiveVolume(%d, %d) = %d, want %d", test.master, test.clip, got, test.want)
		}
	}
}
