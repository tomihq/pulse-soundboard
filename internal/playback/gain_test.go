package playback

import (
	"slices"
	"testing"
)

func TestCopyWithGain(t *testing.T) {
	samples := []float32{-1, 0.5, 1, -0.5}
	output := make([]float32, len(samples))
	for _, test := range []struct {
		gain float32
		want []float32
	}{
		{1, []float32{-1, 0.5, 1, -0.5}},
		{0.28, []float32{-0.28, 0.14, 0.28, -0.14}},
		{0, []float32{0, 0, 0, 0}},
	} {
		CopyWithGain(output, samples, test.gain)
		if !slices.Equal(output, test.want) {
			t.Fatalf("gain %v: got %v, want %v", test.gain, output, test.want)
		}
	}
	if !slices.Equal(samples, []float32{-1, 0.5, 1, -0.5}) {
		t.Fatalf("input samples changed to %v", samples)
	}
}
