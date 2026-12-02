package linux

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strconv"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// Player feeds predecoded PCM to the local PipeWire session on demand.
type Player struct {
	executable string
	wave       []byte
}

func NewPlayer(clip playback.Clip) (*Player, error) {
	executable, err := exec.LookPath("pw-play")
	if err != nil {
		return nil, errors.New("pw-play is required (Ubuntu package: pipewire-bin)")
	}
	return &Player{executable: executable, wave: encodeWave(clip)}, nil
}

func (p *Player) Play(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, p.executable, "-")
	cmd.Stdin = bytes.NewReader(p.wave)
	return runPlayback(ctx, cmd)
}

func (p *Player) PlayFile(ctx context.Context, path string, volume int) error {
	gain := strconv.FormatFloat(float64(volume)/100, 'f', 2, 64)
	cmd := exec.CommandContext(ctx, p.executable, "--volume="+gain, "--", path)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	return runPlayback(ctx, cmd)
}

func runPlayback(ctx context.Context, cmd *exec.Cmd) error {
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("PipeWire playback: %w", err)
	}
	return nil
}

// Send a self-describing WAVE stream, which pw-play can read on stdin.
func encodeWave(clip playback.Clip) []byte {
	const (
		headerSize = 58
		blockAlign = playback.Channels * 4
	)
	dataSize := clip.Frames() * blockAlign
	wave := make([]byte, 0, headerSize+dataSize)
	wave = append(wave, "RIFF"...)
	wave = binary.LittleEndian.AppendUint32(wave, uint32(headerSize+dataSize-8))
	wave = append(wave, "WAVEfmt "...)
	wave = binary.LittleEndian.AppendUint32(wave, 18)
	wave = binary.LittleEndian.AppendUint16(wave, 3) // IEEE float PCM
	wave = binary.LittleEndian.AppendUint16(wave, playback.Channels)
	wave = binary.LittleEndian.AppendUint32(wave, playback.SampleRate)
	wave = binary.LittleEndian.AppendUint32(wave, playback.SampleRate*blockAlign)
	wave = binary.LittleEndian.AppendUint16(wave, blockAlign)
	wave = binary.LittleEndian.AppendUint16(wave, 32)
	wave = binary.LittleEndian.AppendUint16(wave, 0)
	wave = append(wave, "fact"...)
	wave = binary.LittleEndian.AppendUint32(wave, 4)
	wave = binary.LittleEndian.AppendUint32(wave, uint32(clip.Frames()))
	wave = append(wave, "data"...)
	wave = binary.LittleEndian.AppendUint32(wave, uint32(dataSize))

	cursor := clip.Cursor()
	for !cursor.Exhausted() {
		for _, sample := range cursor.Next(4096) {
			wave = binary.LittleEndian.AppendUint32(wave, math.Float32bits(sample))
		}
	}
	return wave
}
