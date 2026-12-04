package library

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

func TestDuplicateSharesAudioThroughReloadAndRemoval(t *testing.T) {
	root := t.TempDir()
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "Alerta.wav")
	if err := os.WriteFile(source, []byte("imported audio"), 0600); err != nil {
		t.Fatal(err)
	}
	first, err := lib.Add(source)
	if err != nil {
		t.Fatal(err)
	}
	// The imported sound uses the same on-disk shape as a legacy sound.
	first, err = lib.AssignShortcut(first.ID, "F5")
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetClipVolume(first.ID, 65); err != nil {
		t.Fatal(err)
	}
	_, err = lib.Duplicate(first.ID+100, i18n.English)
	if err == nil {
		t.Fatal("missing sound was duplicated")
	}
	twin, err := lib.Duplicate(first.ID, i18n.English)
	if err != nil {
		t.Fatal(err)
	}
	assetPath := lib.Path(first)
	if twin.ID == first.ID || twin.Key != "" || twin.Volume != 65 || lib.Path(twin) != assetPath {
		t.Fatalf("unexpected duplicate: %+v, asset %q", twin, lib.Path(twin))
	}
	if _, err := lib.EditSound(twin.ID, "Remate", 25); err != nil {
		t.Fatal(err)
	}
	twin, err = lib.AssignShortcut(twin.ID, "F6")
	if err != nil {
		t.Fatal(err)
	}
	twinOfTwin, err := lib.Duplicate(twin.ID, i18n.English)
	if err != nil {
		t.Fatal(err)
	}
	if twinOfTwin.Volume != 25 || twinOfTwin.Key != "" || lib.Path(twinOfTwin) != assetPath {
		t.Fatalf("duplicate of a duplicate: %+v, asset %q", twinOfTwin, lib.Path(twinOfTwin))
	}
	if original, _ := lib.Find(first.ID); original.Volume != 65 || original.Key != "f5" || original.Name != first.Name {
		t.Fatalf("editing the duplicate changed the original sound: %+v", original)
	}
	files, err := os.ReadDir(lib.SoundsDir())
	if err != nil || len(files) != 1 {
		t.Fatalf("expected one imported file, got %v, %v", files, err)
	}

	if err := lib.Remove(first.ID); err != nil {
		t.Fatal(err)
	}
	lib, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if saved, ok := lib.ByKey("F6"); !ok || saved != twin {
		t.Fatalf("duplicate settings did not persist: %+v, found %v", saved, ok)
	}
	if err := lib.Remove(twin.ID); err != nil {
		t.Fatal(err)
	}
	if path, err := lib.AssetPath(twinOfTwin); err != nil || path != assetPath {
		t.Fatalf("last reference cannot resolve the imported file: %q, %v", path, err)
	}
	if err := lib.Remove(twinOfTwin.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(assetPath); !os.IsNotExist(err) {
		t.Fatalf("expected last removal to delete the imported copy: %v", err)
	}
	if original, err := os.ReadFile(source); err != nil || string(original) != "imported audio" {
		t.Fatalf("source bytes = %q, %v", original, err)
	}
}
