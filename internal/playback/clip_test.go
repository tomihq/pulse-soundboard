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
