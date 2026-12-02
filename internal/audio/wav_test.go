package audio

import (
	"bytes"
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

func pcmWAV(channels uint16, samples []uint16) []byte {
	var file bytes.Buffer
	file.WriteString("RIFF\x00\x00\x00\x00WAVE")
	// An unknown chunk with an odd size must be skipped along with its padding.
	file.WriteString("JUNK\x01\x00\x00\x00a\x00")
	file.WriteString("fmt ")
	binary.Write(&file, binary.LittleEndian, uint32(16))
	binary.Write(&file, binary.LittleEndian, uint16(1))
	binary.Write(&file, binary.LittleEndian, channels)
	binary.Write(&file, binary.LittleEndian, uint32(playback.SampleRate))
	binary.Write(&file, binary.LittleEndian, uint32(playback.SampleRate)*uint32(channels)*2)
	binary.Write(&file, binary.LittleEndian, channels*2)
	binary.Write(&file, binary.LittleEndian, uint16(16))
	file.WriteString("data")
	binary.Write(&file, binary.LittleEndian, uint32(len(samples)*2))
	binary.Write(&file, binary.LittleEndian, samples)
	binary.LittleEndian.PutUint32(file.Bytes()[4:], uint32(file.Len()-8))
	return file.Bytes()
}

func TestDecodeWAV(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channels uint16
		expected []float32
	}{
		{"mono", 1, []float32{-1, -1, .5, .5}},
		{"stereo", 2, []float32{-1, .5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := pcmWAV(tc.channels, []uint16{32768, 16384})
			got, err := decodeWAV(bytes.NewReader(file), int64(len(file)))
			if err != nil || !reflect.DeepEqual(got, tc.expected) {
				t.Fatalf("decodeWAV() = %v, %v", got, err)
			}
		})
	}
}

func TestDecodeWAVRejectsIncompleteData(t *testing.T) {
	for _, file := range [][]byte{
		pcmWAV(2, []uint16{1}),         // incomplete stereo frame
		pcmWAV(2, []uint16{1, 2})[:45], // truncated container
		pcmWAV(1, nil),                 // no frames
	} {
		if _, err := decodeWAV(bytes.NewReader(file), int64(len(file))); err == nil {
			t.Fatal("malformed input was accepted")
		}
	}
}
