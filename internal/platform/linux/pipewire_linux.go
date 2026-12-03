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
	"sync"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// Player plays local audio through the PipeWire session on demand.
type Player struct {
	executable string
	wave       []byte
	mu         sync.Mutex
	current    *exec.Cmd
	paused     bool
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

func (p *Player) Play(ctx context.Context) error {
	if len(p.wave) == 0 {
		return errors.New("no startup clip was loaded")
	}
	cmd := exec.CommandContext(ctx, p.executable, "-")
	cmd.Stdin = bytes.NewReader(p.wave)
	return runPlayback(ctx, cmd, p)
}

func (p *Player) PlayClip(ctx context.Context, clip playback.Clip) error {
	return p.PlayClipLoop(ctx, clip, false)
}

func (p *Player) PlayClipLoop(ctx context.Context, clip playback.Clip, loop bool) error {
	for {
		cmd := exec.CommandContext(ctx, p.executable, "-")
		cmd.Stdin = bytes.NewReader(encodeWave(clip))
		if err := runPlayback(ctx, cmd, p); err != nil {
			return err
		}
		if !loop {
			return nil
		}
	}
}

func (p *Player) PlayFile(ctx context.Context, path string, volume int) error {
	return p.PlayFileLoop(ctx, path, volume, false)
}

func (p *Player) PlayFileLoop(ctx context.Context, path string, volume int, loop bool) error {
	gain := strconv.FormatFloat(float64(volume)/100, 'f', 2, 64)
	for {
		cmd := exec.CommandContext(ctx, p.executable, "--volume="+gain, "--", path)
		cmd.Env = append(os.Environ(), "LC_ALL=C")
		if err := runPlayback(ctx, cmd, p); err != nil {
			return err
		}
		if !loop {
			return nil
		}
	}
}

func (p *Player) Pause() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil || p.current.Process == nil {
		return errors.New("no sound is currently playing")
	}
	if p.paused {
		return nil
	}
	if err := p.current.Process.Signal(syscall.SIGSTOP); err != nil {
		return fmt.Errorf("pause PipeWire playback: %w", err)
	}
	p.paused = true
	return nil
}

func (p *Player) Resume() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == nil || p.current.Process == nil {
		return errors.New("no sound is currently playing")
	}
	if !p.paused {
		return nil
	}
	if err := p.current.Process.Signal(syscall.SIGCONT); err != nil {
		return fmt.Errorf("resume PipeWire playback: %w", err)
	}
	p.paused = false
	return nil
}

func runPlayback(ctx context.Context, cmd *exec.Cmd, p *Player) error {
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("PipeWire playback: %w", err)
	}
	p.mu.Lock()
	p.current = cmd
	p.paused = false
	p.mu.Unlock()
	err := cmd.Wait()
	p.mu.Lock()
	if p.current == cmd {
		p.current = nil
		p.paused = false
	}
	p.mu.Unlock()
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
