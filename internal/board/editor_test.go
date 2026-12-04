package board

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

func TestDraftAndShortcutUseSameAudio(t *testing.T) {
	lib, err := library.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("..", "audio", "testdata", "tone.mp3")
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sound, err := lib.Add(path)
	if err != nil {
		t.Fatal(err)
	}
	sound, err = lib.AssignShortcut(sound.ID, "F6")
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := lib.Duplicate(sound.ID, i18n.English)
	if err != nil {
		t.Fatal(err)
	}

	wake := make(chan struct{}, 1)
	var rendered [][]float32
	var gains []float64
	var stopped int
	p := NewPlayback(context.Background(), lib, nil, func() {
		select {
		case wake <- struct{}{}:
		default:
		}
	},
		func(_ context.Context, clip playback.Clip, gain float64, loop bool, _ func(error)) (Output, error) {
			if !loop {
				t.Fatal("loop setting was lost")
			}
			cursor := clip.Cursor()
			rendered = append(rendered, slices.Clone(cursor.Next(uint32(clip.Frames()))))
			gains = append(gains, gain)
			return Output{Stop: func() { stopped++ }}, nil
		})
	defer p.Shutdown()
	await := func(complete func() bool) {
		t.Helper()
		timeout := time.After(3 * time.Second)
		for !complete() {
			select {
			case <-wake:
			case <-timeout:
				t.Fatal("timed out waiting for audio")
			}
		}
	}
	p.OpenEditor(sound)
	await(func() bool {
		e, ready := p.EditorResult()
		if ready && e.Err != nil {
			t.Fatal(e.Err)
		}
		return ready
	})
	edit := library.Region{Start: 50, End: 250, In: 20, Out: 10, Loop: true}
	if err := p.Preview(edit, 35); err != nil {
		t.Fatal(err)
	}
	await(func() bool { p.Finished(); return len(rendered) == 1 })
	if p.SoundState(sound.ID).HasPlayback || !p.Previewing() {
		t.Fatal("preview was shown as a playing board sound")
	}
	var boardStopped bool
	if err := p.Start(duplicate, func(func(error)) (Output, error) {
		return Output{Stop: func() { boardStopped = true }}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if !p.Previewing() || !p.SoundState(duplicate.ID).HasPlayback {
		t.Fatal("preview and board sound should coexist")
	}
	p.CloseEditor()
	if saved, _ := lib.Find(sound.ID); saved.Region != (library.Region{}) || saved.Volume != 100 || stopped != 1 {
		t.Fatalf("Cancel changed the saved sound or did not stop preview: %+v, stops %d", saved, stopped)
	}

	if boardStopped || !p.SoundState(duplicate.ID).HasPlayback {
		t.Fatal("closing the editor stopped a board sound")
	}

	p.OpenEditor(sound)
	if _, err := p.SaveEditor("Editado", 35, edit); err != nil {
		t.Fatal(err)
	}
	p.CloseEditor()
	if _, found, err := p.PlayShortcut("F6"); !found || err != nil {
		t.Fatalf("shortcut %v, %v", found, err)
	}
	await(func() bool { p.Finished(); return len(rendered) == 2 })
	if !slices.Equal(rendered[0], rendered[1]) || !slices.Equal(gains, []float64{.35, .35}) {
		t.Fatal("preview and shortcut did not produce the same sound")
	}
	if saved, _ := lib.Find(duplicate.ID); saved.Region != (library.Region{}) {
		t.Fatal("the duplicate's settings changed")
	}
	if data, err := os.ReadFile(lib.Path(sound)); err != nil || !slices.Equal(data, original) {
		t.Fatal("original audio changed")
	}
}
