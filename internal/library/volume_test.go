package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVolumePersistenceAndReset(t *testing.T) {
	root := t.TempDir()
	legacy := `{"next_id":2,"sort_mode":"manual","sounds":[{"id":1,"name":"Original","extension":".wav","volume":35}]}`
	if err := os.WriteFile(filepath.Join(root, "library.json"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	lib, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	sound, found := lib.Find(1)
	if !found || sound.Volume != 35 || lib.MasterVolume() != MaxVolume {
		t.Fatalf("legacy volume: master %d, clip %+v", lib.MasterVolume(), sound)
	}
	path := lib.Path(sound)
	if err := os.WriteFile(path, []byte("original audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetMasterVolume(80); err != nil {
		t.Fatal(err)
	}
	if gain := EffectiveGain(lib.MasterVolume(), sound.Volume); gain != 0.28 {
		t.Fatalf("gain = %v, want 0.28", gain)
	}
	if err := lib.SetMasterVolume(0); err != nil {
		t.Fatal(err)
	}
	if err := lib.SetMasterVolume(101); err == nil || lib.MasterVolume() != 0 {
		t.Fatal("invalid master changed the saved level")
	}
	if err := lib.SetClipVolume(sound.ID, -1); err == nil {
		t.Fatal("negative clip volume was accepted")
	}
	edited, err := lib.EditSound(sound.ID, "Edited", 72)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lib.EditSound(sound.ID, "", 5); err == nil {
		t.Fatal("invalid edit was accepted")
	}
	second, err := lib.Add(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := lib.SetClipVolume(second.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := lib.SortBy(SortName); err != nil {
		t.Fatal(err)
	}
	if err := lib.Move(edited.ID, 1); err != nil {
		t.Fatal(err)
	}
	lib, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := lib.Find(sound.ID)
	second, _ = lib.Find(second.ID)
	if got != edited || second.Volume != 0 || lib.MasterVolume() != 0 ||
		EffectiveGain(lib.MasterVolume(), got.Volume) != 0 || EffectiveGain(MaxVolume, second.Volume) != 0 {
		t.Fatalf("saved levels: master %d, clips %+v and %+v", lib.MasterVolume(), got, second)
	}
	if err := lib.ResetVolumes(); err != nil {
		t.Fatal(err)
	}
	lib, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if lib.MasterVolume() != MaxVolume {
		t.Fatalf("reset master = %d", lib.MasterVolume())
	}
	for _, clip := range lib.Sounds() {
		data, err := os.ReadFile(lib.Path(clip))
		if clip.Volume != MaxVolume || err != nil || string(data) != "original audio" {
			t.Fatalf("reset clip %+v, contents %q, err %v", clip, data, err)
		}
	}
}
