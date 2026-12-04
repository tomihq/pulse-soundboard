package audio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

func TestPrepareExactRangeAndFades(t *testing.T) {
	const hz = playback.SampleRate
	source := make([]uint16, hz*40)
	for index := 4200 * hz / 1000; index < 8600*hz/1000; index++ {
		source[index] = 16384
	}
	path := filepath.Join(t.TempDir(), "tone.wav")
	if err := os.WriteFile(path, pcmWAV(1, source), 0600); err != nil {
		t.Fatal(err)
	}
	wave, err := Analyze(context.Background(), path)
	if err != nil || wave.Duration != 40000 || len(wave.Peaks) > 512 {
		t.Fatalf("wave duration %d, peaks %d, error %v", wave.Duration, len(wave.Peaks), err)
	}
	clip, err := Prepare(context.Background(), path, library.Region{Start: 4200, End: 8600, In: 100, Out: 100})
	if err != nil || clip.Frames() != hz*44/10 {
		t.Fatalf("frames %d, error %v", clip.Frames(), err)
	}
	cursor := clip.Cursor()
	samples := cursor.Next(uint32(clip.Frames()))
	if samples[0] != 0 || samples[len(samples)/2] != .5 || samples[len(samples)-1] != 0 {
		t.Fatal("prepared audio has the wrong selection or envelope")
	}
	if _, err := Prepare(context.Background(), path, library.Region{Start: 8600, End: 90000}); err == nil {
		t.Fatal("range extending past EOF was accepted")
	}
}

func TestCompressedFormats(t *testing.T) {
	for _, name := range []string{"tone.mp3", "vorbis.ogg", "opus.ogg"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("testdata", name)
			wave, err := Analyze(context.Background(), path)
			if err != nil || wave.Duration < 400 || wave.Duration > 600 {
				t.Fatalf("wave duration %d, error %v", wave.Duration, err)
			}
			if name == "opus.ogg" && wave.Duration != 460 {
				t.Fatalf("Opus duration with pre-skip and end trim = %d ms, want 460 ms", wave.Duration)
			}
			clip, err := Prepare(context.Background(), path, library.Region{Start: 100, End: 300})
			if err != nil || clip.Frames() != playback.SampleRate/5 {
				t.Fatalf("frames %d, error %v", clip.Frames(), err)
			}
			cursor := clip.Cursor()
			for _, sample := range cursor.Next(uint32(clip.Frames())) {
				if sample > .1 {
					return
				}
			}
			t.Fatal("decoded tone is silent")
		})
	}
}
