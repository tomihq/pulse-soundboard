package library

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestImportReportsSkippedFilesAndPersistsSuccessfulImports(t *testing.T) {
	root := t.TempDir()
	source := t.TempDir()
	first := filepath.Join(source, "Zeta.WAV")
	second := filepath.Join(source, "Alerta espacial 🚀.ogg")
	for _, file := range []string{first, second} {
		if err := os.WriteFile(file, []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SortBy(SortName); err != nil {
		t.Fatal(err)
	}
	result := lib.Import([]string{first, filepath.Join(source, "missing.mp3"), "", second})
	if len(result.Sounds) != 2 || result.Skipped != 2 || !errors.Is(result.Err, os.ErrNotExist) {
		t.Fatalf("unexpected import result: %+v", result)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	sounds := reopened.Sounds()
	if len(sounds) != 2 || sounds[0] != result.Sounds[1] || sounds[1] != result.Sounds[0] {
		t.Fatalf("unexpected saved library: %+v", sounds)
	}
	for _, sound := range sounds {
		data, err := os.ReadFile(reopened.Path(sound))
		if err != nil || string(data) != "fixture" {
			t.Fatalf("imported copy of %q = %q, %v", sound.Name, data, err)
		}
	}
}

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
	first.Name, first.Key, first.Volume = "Nueva alerta", "j", 70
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

}

func TestLegacySortAndManualMoveArePersisted(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"next_id":3,"sounds":[{"id":1,"name":"Zeta","extension":".wav","volume":100},{"id":2,"name":"Alpha","extension":".wav","volume":100}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"sort_mode":"name"}`), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if lib.SortMode() != SortName || lib.Sounds()[0].ID != 2 {
		t.Fatalf("legacy mode and order = %s, %v", lib.SortMode(), lib.Sounds())
	}
	if err := lib.Move(1, -1); err != nil {
		t.Fatal(err)
	}
	lib, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if lib.SortMode() != SortManual || lib.Sounds()[0].ID != 1 {
		t.Fatalf("saved mode and order = %s, %v", lib.SortMode(), lib.Sounds())
	}
}

func TestShortcutConflictReportsTheExistingOwner(t *testing.T) {
	dir := t.TempDir()
	catalog := `{"next_id":3,"sounds":[{"id":1,"name":"First","extension":".wav","volume":100},{"id":2,"name":"Second","extension":".wav","volume":100}]}`
	if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte(catalog), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []int{1, 2} {
		if _, err := lib.AssignShortcut(owner, "Ctrl+F9"); err != nil {
			t.Fatal(err)
		}
		other := 3 - owner
		_, err := lib.AssignShortcut(other, "ctrl+f9")
		var conflict *ShortcutConflict
		if !errors.As(err, &conflict) || conflict.AssignedTo.ID != owner {
			t.Fatalf("conflict assigning sound %d: %v", other, err)
		}
		if _, err := lib.AssignShortcut(owner, ""); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRenamePersistsMetadataAndPreservesTheAudio(t *testing.T) {
	dir := t.TempDir()
	lib, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "Original.wav")
	if err := os.WriteFile(source, []byte("sound"), 0600); err != nil {
		t.Fatal(err)
	}
	sound, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.Rename(sound.ID, " "); err == nil {
		t.Fatal("a blank name was accepted")
	}
	if unchanged, _ := lib.Find(sound.ID); unchanged != sound {
		t.Fatalf("invalid draft changed the saved sound: %+v", unchanged)
	}
	renamed, err := lib.Rename(sound.ID, "  Nuevo nombre  ")
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if saved, _ := reopened.Find(sound.ID); saved != renamed || saved.Name != "Nuevo nombre" || reopened.Path(saved) != lib.Path(sound) {
		t.Fatalf("saved sound = %+v", saved)
	}
	if contents, err := os.ReadFile(reopened.Path(renamed)); err != nil || string(contents) != "sound" {
		t.Fatalf("audio changed: %q, %v", contents, err)
	}
}
