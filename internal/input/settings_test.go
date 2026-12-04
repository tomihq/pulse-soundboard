//go:build linux || windows

package input

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func TestSavingInputSettingsPreservesLegacySort(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"sort_mode":"recent","global_hotkeys":true,"input_backend":"unknown"}`), 0600); err != nil {
		t.Fatal(err)
	}
	settings := LoadSettings(dir)
	if !settings.GlobalHotkeys || settings.InputBackend != "auto" || settings.Language != i18n.English {
		t.Fatalf("loaded input settings: %+v", settings)
	}

	settings.GlobalHotkeys = false
	settings.Language = "es"
	if err := settings.Save(dir); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(dir); got != settings {
		t.Fatalf("saved input settings = %+v, want %+v", got, settings)
	}
	lib, err := library.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if lib.SortMode() != library.SortRecent {
		t.Fatalf("saving input settings changed the legacy sort mode to %q", lib.SortMode())
	}
}

func TestLoadSettingsDefaultsToEnglish(t *testing.T) {
	dir := t.TempDir()
	if got := LoadSettings(dir).Language; got != i18n.English {
		t.Fatalf("new settings language = %q", got)
	}
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"language":"unknown","global_hotkeys":false}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := LoadSettings(dir); got.Language != i18n.English || got.GlobalHotkeys {
		t.Fatalf("loaded settings = %+v", got)
	}
}
