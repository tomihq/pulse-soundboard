package audio

import "errors"

const (
	SampleRate = 48000
	Channels   = 2
)

// The stream and player belong to the audio worker.
type renderStream interface {
	capacity() uint32
	padding() (uint32, error)
	write([]float32) error
	start() error
	stop() error
}

type player struct {
	stream  renderStream
	clip    []float32
	cursor  int
	running bool
}

func (p *player) play() error {
	p.cursor = 0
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

func (p *player) onRenderEvent() error {
	padding, err := p.stream.padding()
	if err != nil {
		return err
	}
	if p.cursor == len(p.clip) && padding == 0 {
		return p.stop()
	}
	capacity := p.stream.capacity()
	if padding > capacity {
		return errors.New("WASAPI reported padding larger than the render buffer")
	}
	return p.fill(capacity - padding)
}

func (p *player) fill(frames uint32) error {
	count := min(int(frames)*Channels, len(p.clip)-p.cursor)
	if count == 0 {
		return nil
	}
	end := p.cursor + count
	if err := p.stream.write(p.clip[p.cursor:end]); err != nil {
		return err
	}
	p.cursor = end
	return nil
}

func (p *player) stop() error {
	if !p.running {
		return nil
	}
	if err := p.stream.stop(); err != nil {
		return err
	}
	p.running = false
	return nil
}
