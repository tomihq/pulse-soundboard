package linux

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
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
		return nil, i18n.Msg("error_pipewire_dependency")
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

func (p *Player) StartFile(ctx context.Context, path string, gain float64, done func(error)) (board.Output, error) {
	return startPipeWire(ctx, func(ctx context.Context) *exec.Cmd {
		level := strconv.FormatFloat(gain, 'f', -1, 64)
		cmd := exec.CommandContext(ctx, p.executable, "--volume="+level, "--", path)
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

func (p *Player) StartPrepared(ctx context.Context, clip playback.Clip, gain float64, loop bool, done func(error)) (board.Output, error) {
	reader := &pcmInput{cursor: clip.Cursor(), loop: loop}
	return startPipeWire(ctx, func(ctx context.Context) *exec.Cmd {
		cmd := exec.CommandContext(ctx, p.executable, "--format=f32", "--rate=48000", "--channels=2", "--volume="+strconv.FormatFloat(gain, 'f', -1, 64), "-")
		cmd.Stdin = reader
		return cmd
	}, done)
}

type pcmInput struct {
	cursor  playback.Cursor
	loop    bool
	buffer  [8192]byte
	pending []byte
}

func (p *pcmInput) Read(out []byte) (int, error) {
	if len(p.pending) == 0 {
		if p.cursor.Exhausted() {
			if !p.loop {
				return 0, io.EOF
			}
			p.cursor.Rewind()
		}
		block := p.cursor.Next(uint32(len(p.buffer) / 8))
		for i, sample := range block {
			binary.LittleEndian.PutUint32(p.buffer[i*4:], math.Float32bits(sample))
		}
		p.pending = p.buffer[:len(block)*4]
	}
	n := copy(out, p.pending)
	p.pending = p.pending[n:]
	return n, nil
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
