package audio

import (
	"encoding/binary"
	"errors"
	"io"
	"os"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// LoadWAV decodes up to one minute of 48 kHz mono or stereo PCM16 to stereo float32.
func LoadWAV(path string) (playback.Clip, error) {
	file, err := os.Open(path)
	if err != nil {
		return playback.Clip{}, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return playback.Clip{}, err
	}
	if !stat.Mode().IsRegular() {
		return playback.Clip{}, errors.New("WAV must be a regular local file")
	}
	samples, err := decodeWAV(file, stat.Size())
	if err != nil {
		return playback.Clip{}, err
	}
	return playback.NewClip(samples)
}

func decodeWAV(input io.ReaderAt, size int64) ([]float32, error) {
	var clip []float32
	err := scanWave(input, size, true, func(_ int, channels int, block []float32) error {
		for i := 0; i < len(block); i += channels {
			clip = append(clip, block[i], block[i+channels-1])
		}
		return nil
	})
	return clip, err
}

func pcm16(sample []byte) float32 {
	return float32(int16(binary.LittleEndian.Uint16(sample))) / 32768
}
