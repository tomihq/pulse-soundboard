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
	"strings"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// Player plays local audio through the PipeWire session on demand.
type Player struct {
	executable string
	wave       []byte
}

func NewPlayer(clip playback.Clip) (*Player, error) {
	executable, err := exec.LookPath("pw-play")
	if err != nil {
		return nil, errors.New("pw-play is required (Ubuntu package: pipewire-bin)")
	}
	player := &Player{executable: executable}
	if clip.Frames() > 0 {
		player.wave = encodeWave(clip)
	}
	return player, nil
}

func (p *Player) toneCommand(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, p.executable, "-")
	cmd.Stdin = bytes.NewReader(p.wave)
	return cmd
}

func (p *Player) Play(ctx context.Context) error {
	if len(p.wave) == 0 {
		return errors.New("no startup clip was loaded")
	}
	var stderr bytes.Buffer
	cmd := p.toneCommand(ctx)
	cmd.Stderr = &stderr
	return pipeWireError(ctx, &stderr, cmd.Run())
}

func (p *Player) StartFile(ctx context.Context, path string, volume int, done func(error)) (board.Output, error) {
	return startPipeWire(ctx, func(ctx context.Context) *exec.Cmd {
		gain := strconv.FormatFloat(float64(volume)/100, 'f', 2, 64)
		cmd := exec.CommandContext(ctx, p.executable, "--volume="+gain, "--", path)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		return cmd
	}, done)
}

func (p *Player) StartTone(ctx context.Context, done func(error)) (board.Output, error) {
	if len(p.wave) == 0 {
		return board.Output{}, errors.New("no startup clip was loaded")
	}
	return startPipeWire(ctx, p.toneCommand, done)
}

func startPipeWire(ctx context.Context, command func(context.Context) *exec.Cmd, done func(error)) (board.Output, error) {
	ctx, cancel := context.WithCancel(ctx)
	var stderr bytes.Buffer
	cmd := command(ctx)
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		cancel()
		return board.Output{}, fmt.Errorf("start PipeWire playback: %w", err)
	}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		err := pipeWireError(ctx, &stderr, cmd.Wait())
		if !errors.Is(err, context.Canceled) {
			done(err)
		}
	}()
	return board.Output{
		Stop: func() {
			cancel()
			<-finished
		},
		SetPaused: func(paused bool) error {
			signal := syscall.SIGCONT
			if paused {
				signal = syscall.SIGSTOP
			}
			return cmd.Process.Signal(signal)
		},
	}, nil
}

func pipeWireError(ctx context.Context, stderr *bytes.Buffer, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if detail := strings.TrimSpace(stderr.String()); detail != "" {
			return fmt.Errorf("PipeWire playback: %w: %s", err, detail)
		}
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
