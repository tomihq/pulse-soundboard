package update

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

func TestDismissedOfferStaysInSettings(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	release := &Release{Version: "0.3.0"}
	desktop := &Desktop{store: store, installed: "0.2.0", target: Target{Package: WindowsPortable}}
	desktop.applyEvent(event{release: release})
	if !desktop.IsOpen() {
		t.Fatal("first offer did not open")
	}
	desktop.Act(Secondary)
	_, highlight, _ := desktop.Settings(i18n.English)
	if desktop.IsOpen() || !highlight {
		t.Fatal("dismissed offer should remain highlighted in Settings")
	}
	reopened := &Desktop{store: store, installed: "0.2.0", target: desktop.target}
	reopened.applyEvent(event{release: release})
	if reopened.IsOpen() {
		t.Fatal("same release prompted again")
	}
	state, err := store.State()
	if err != nil || state.Accepted != nil {
		t.Fatalf("dismissal recorded download consent: %+v, %v", state, err)
	}
	reopened.Open()
	reopened.Act(Skip)
	_, highlight, _ = reopened.Settings(i18n.English)
	if reopened.IsOpen() || highlight {
		t.Fatal("skipped offer should no longer be highlighted")
	}
}

func TestRestartRequiresConfirmationAndIdlePlayback(t *testing.T) {
	d := &Desktop{phase: Ready, open: true, installOnClose: true, cancel: func() {}}
	d.Act(Primary)
	if d.phase != Confirming || d.ShouldClose() {
		t.Fatal("restart requested before confirmation")
	}
	d.ConfirmRestart(true)
	d.Poll(true)
	if d.phase != Waiting || d.ShouldClose() {
		t.Fatal("closed while audio was still active")
	}
	d.Act(Secondary)
	d.Poll(false)
	if d.ShouldClose() {
		t.Fatal("restarted after user canceled")
	}
	d.Act(Primary)
	d.ConfirmRestart(true)
	d.Poll(false)
	install, restart := d.Stop()
	if !d.ShouldClose() || !install || !restart {
		t.Fatal("confirmed update did not proceed after audio finished")
	}

	postponed := &Desktop{phase: Ready, open: true, installOnClose: true, cancel: func() {}}
	postponed.Act(Secondary)
	install, restart = postponed.Stop()
	if postponed.IsOpen() || postponed.ShouldClose() || !install || restart {
		t.Fatal("postponed update should install on normal close without reopening")
	}
}

func TestPortableInstallReplacesOnlyExecutable(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "pulse-soundboard")
	settings := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(target, []byte("previous"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte("preferences"), 0600); err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	gzipWriter := gzip.NewWriter(&archive)
	tarWriter := tar.NewWriter(gzipWriter)
	for name, data := range map[string]string{"pulse-soundboard": "replacement", "settings.json": "other"} {
		if err := tarWriter.WriteHeader(&tar.Header{Name: name, Mode: 0755, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "package")
	if err := os.WriteFile(path, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installTar(path, target); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{target: "replacement", settings: "preferences"} {
		got, err := os.ReadFile(name)
		if err != nil || string(got) != want {
			t.Fatalf("read %s = %q, %v; want %q", name, got, err, want)
		}
	}
}
