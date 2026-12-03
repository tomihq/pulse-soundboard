package playback

import (
	"slices"
	"testing"
)

func TestClipCursorsAdvanceIndependently(t *testing.T) {
	clip, err := NewClip([]float32{1, 2, 3, 4})
	if err != nil {
		t.Fatal(err)
	}
	first, second := clip.Cursor(), clip.Cursor()
	if got := first.Next(1); !slices.Equal(got, []float32{1, 2}) || cap(got) != len(got) {
		t.Fatalf("first frame: %v with capacity %d", got, cap(got))
	}
	if got := second.Next(1); !slices.Equal(got, []float32{1, 2}) {
		t.Fatalf("second cursor did not start at the beginning: %v", got)
	}
	if got := first.Next(^uint32(0)); !slices.Equal(got, []float32{3, 4}) || !first.Exhausted() {
		t.Fatalf("expected just the remaining frame: %v", got)
	}
	if second.Exhausted() {
		t.Fatal("advancing the first cursor exhausted the second")
	}
	first.Rewind()
	if got := first.Next(1); !slices.Equal(got, []float32{1, 2}) {
		t.Fatalf("rewound first frame: %v", got)
	}
}

func TestNewClipRejectsIncompleteStereo(t *testing.T) {
	for _, samples := range [][]float32{nil, {1, 2, 3}} {
		if _, err := NewClip(samples); err == nil {
			t.Fatalf("accepted %d samples", len(samples))
		}
	}
}

func TestProcessAppliesTrimGainAndFades(t *testing.T) {
	samples := make([]float32, 480*2)
	for i := range samples {
		samples[i] = 1
	}
	clip, err := NewClip(samples)
	if err != nil {
		t.Fatal(err)
	}
	got, err := clip.Process(5, 10, 50, 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got.Frames() != 240 {
		t.Fatalf("processed frames = %d, want 240", got.Frames())
	}
	cursor := got.Cursor()
	first := cursor.Next(1)
	if first[0] != 0 || first[1] != 0 {
		t.Fatalf("fade-in first frame = %v, want silence", first)
	}
	middle := cursor.Next(48)
	if middle[len(middle)-2] < .49 || middle[len(middle)-2] > .51 {
		t.Fatalf("mid-clip gain = %v, want 0.5", middle[len(middle)-2])
	}
	last := cursor.Next(191)
	if last[len(last)-2] != 0 || last[len(last)-1] != 0 {
		t.Fatalf("fade-out last frame = %v, want silence", last[len(last)-2:])
	}
}

func TestProcessRejectsEmptyTrim(t *testing.T) {
	clip, _ := NewClip([]float32{1, 1})
	if _, err := clip.Process(1, 1, 100, 0, 0); err == nil {
		t.Fatal("expected invalid trim to be rejected")
	}
}
