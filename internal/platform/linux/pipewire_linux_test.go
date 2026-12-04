package linux

import (
	"encoding/binary"
	"io"
	"math"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

func TestPreparedPCMRepeatsAcrossReads(t *testing.T) {
	clip, err := playback.NewClip([]float32{.25, -.25, .5, -.5})
	if err != nil {
		t.Fatal(err)
	}
	want := []float32{.25, -.25, .5, -.5, .25, -.25, .5, -.5}
	reader := &pcmInput{cursor: clip.Cursor(), loop: true}
	for i, value := range want {
		var encoded [4]byte
		if _, err := io.ReadFull(reader, encoded[:]); err != nil {
			t.Fatal(err)
		}
		if got := math.Float32frombits(binary.LittleEndian.Uint32(encoded[:])); got != value {
			t.Fatalf("sample %d = %v, want %v", i, got, value)
		}
	}
}
