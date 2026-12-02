package audio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
)

// Tone builds the default probe clip with a short fade at both ends.
func Tone() []float32 {
	const frames = SampleRate / 2
	const fadeFrames = SampleRate / 100
	clip := make([]float32, frames*Channels)
	for frame := range frames {
		envelope := float64(min(frame, frames-1-frame, fadeFrames)) / fadeFrames
		sample := float32(.15 * envelope * math.Sin(2*math.Pi*440*float64(frame)/SampleRate))
		clip[frame*Channels] = sample
		clip[frame*Channels+1] = sample
	}
	return clip
}

// LoadWAV decodes up to one minute of 48 kHz mono or stereo PCM16 to stereo float32.
func LoadWAV(path string) ([]float32, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, errors.New("WAV must be a regular local file")
	}
	return decodeWAV(file, stat.Size())
}

func decodeWAV(input io.ReaderAt, size int64) ([]float32, error) {
	var header [12]byte
	if _, err := input.ReadAt(header[:], 0); err != nil {
		return nil, fmt.Errorf("read WAV header: %w", err)
	}
	if string(header[:4]) != "RIFF" || string(header[8:]) != "WAVE" {
		return nil, errors.New("expected a RIFF/WAVE file")
	}
	end := int64(binary.LittleEndian.Uint32(header[4:8])) + 8
	if end < 12 || end > size {
		return nil, errors.New("invalid WAV container length")
	}

	var channels int
	var dataOffset, dataSize int64
	for pos := int64(12); pos < end; {
		if end-pos < 8 {
			return nil, errors.New("incomplete WAV chunk header")
		}
		var chunk [8]byte
		if _, err := input.ReadAt(chunk[:], pos); err != nil {
			return nil, err
		}
		length := int64(binary.LittleEndian.Uint32(chunk[4:]))
		pos += 8
		next := pos + length + length%2
		if next > end {
			return nil, errors.New("WAV chunk exceeds container length")
		}
		switch string(chunk[:4]) {
		case "fmt ":
			if length < 16 || channels != 0 {
				return nil, errors.New("invalid WAV format chunk")
			}
			var format [16]byte
			if _, err := input.ReadAt(format[:], pos); err != nil {
				return nil, err
			}
			channels = int(binary.LittleEndian.Uint16(format[2:4]))
			if binary.LittleEndian.Uint16(format[:2]) != 1 ||
				binary.LittleEndian.Uint32(format[4:8]) != SampleRate ||
				binary.LittleEndian.Uint16(format[14:16]) != 16 ||
				(channels != 1 && channels != Channels) ||
				int(binary.LittleEndian.Uint16(format[12:14])) != channels*2 {
				return nil, errors.New("expected 48 kHz PCM16 WAV with one or two channels")
			}
		case "data":
			if dataOffset != 0 {
				return nil, errors.New("duplicate WAV data chunk")
			}
			dataOffset, dataSize = pos, length
		}
		pos = next
	}

	if channels == 0 || dataSize == 0 || dataSize%int64(channels*2) != 0 {
		return nil, errors.New("WAV is missing complete PCM frames")
	}
	frameCount := dataSize / int64(channels*2)
	if frameCount > SampleRate*60 {
		return nil, errors.New("WAV exceeds the prototype's 60 second limit")
	}
	frames := int(frameCount)
	reader := io.NewSectionReader(input, dataOffset, dataSize)
	clip := make([]float32, frames*Channels)
	var block [4096]byte
	for frame := 0; frame < frames; {
		count := min(len(block)/(channels*2), frames-frame)
		if _, err := io.ReadFull(reader, block[:count*channels*2]); err != nil {
			return nil, fmt.Errorf("read WAV samples: %w", err)
		}
		for i := range count {
			source := i * channels * 2
			dest := (frame + i) * Channels
			clip[dest] = pcm16(block[source:])
			clip[dest+1] = pcm16(block[source+(channels-1)*2:])
		}
		frame += count
	}
	return clip, nil
}

func pcm16(sample []byte) float32 {
	return float32(int16(binary.LittleEndian.Uint16(sample))) / 32768
}
