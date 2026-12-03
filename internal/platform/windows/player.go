package windows

import (
	"errors"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// The stream and player belong to the audio worker.
type renderStream interface {
	capacity() uint32
	padding() (uint32, error)
	write([]float32) error
	start() error
	stop() error
	pause() error
}

type player struct {
	stream  renderStream
	cursor  playback.Cursor
	running bool
	paused  bool
}

func (p *player) play() error {
	if p.paused {
		if err := p.stop(); err != nil {
			return err
		}
	}
	p.cursor.Rewind()
	if p.running {
		return nil
	}
	if err := p.fill(p.stream.capacity()); err != nil {
		return err
	}
	if err := p.stream.start(); err != nil {
		return err
	}
	p.running = true
	return nil
}

func (p *player) pause() error {
	if !p.running || p.paused {
		return nil
	}
	if err := p.stream.pause(); err != nil {
		return err
	}
	p.running = false
	p.paused = true
	return nil
}

func (p *player) resume() error {
	if !p.paused {
		return nil
	}
	if err := p.stream.start(); err != nil {
		return err
	}
	p.running = true
	p.paused = false
	return nil
}

func (p *player) onRenderEvent() error {
	padding, err := p.stream.padding()
	if err != nil {
		return err
	}
	if p.cursor.Exhausted() && padding == 0 {
		return p.stop()
	}
	capacity := p.stream.capacity()
	if padding > capacity {
		return errors.New("audio stream reported padding larger than the render buffer")
	}
	return p.fill(capacity - padding)
}

func (p *player) fill(frames uint32) error {
	samples := p.cursor.Next(frames)
	if len(samples) == 0 {
		return nil
	}
	return p.stream.write(samples)
}

func (p *player) stop() error {
	if !p.running && !p.paused {
		return nil
	}
	if err := p.stream.stop(); err != nil {
		return err
	}
	p.running = false
	p.paused = false
	return nil
}
