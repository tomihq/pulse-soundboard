package board

import (
	"context"
	"fmt"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

// StartFile starts a platform output. Its stop function releases the output and
// waits for any pending completion callback to finish.
type StartFile func(context.Context, string, int, func(error)) (stop func(), err error)

type Playback struct {
	ctx     context.Context
	library *library.Library
	output  StartFile
	notify  func()
	active  *playbackRun
}

type playbackRun struct {
	sound library.Sound
	stop  func()
	done  chan error
}

// NewPlayback creates playback state for one event loop. The output can report
// completion from a background thread. Notify wakes the owning event loop.
func NewPlayback(ctx context.Context, lib *library.Library, output StartFile, notify func()) *Playback {
	return &Playback{ctx: ctx, library: lib, output: output, notify: notify}
}

func (p *Playback) ActiveID() int {
	if p.active == nil {
		return 0
	}
	return p.active.sound.ID
}

func (p *Playback) PlayID(id int) (library.Sound, error) {
	sound, ok := p.library.Find(id)
	if !ok {
		return library.Sound{}, fmt.Errorf("sound %d not found", id)
	}
	return sound, p.Play(sound)
}

func (p *Playback) PlayShortcut(key string) (library.Sound, bool, error) {
	sound, ok := p.library.ByKey(key)
	if !ok {
		return library.Sound{}, false, nil
	}
	return sound, true, p.Play(sound)
}

func (p *Playback) Play(sound library.Sound) error {
	path, err := p.library.AssetPath(sound)
	if err != nil {
		return err
	}
	return p.Start(sound, func(done func(error)) (func(), error) {
		return p.output(p.ctx, path, sound.Volume, done)
	})
}

// Start replaces the current sound. The terminal uses this for the probe clip.
func (p *Playback) Start(sound library.Sound, start func(func(error)) (func(), error)) error {
	p.Stop()
	run := &playbackRun{sound: sound, done: make(chan error, 1)}
	stop, err := start(func(err error) {
		select {
		case run.done <- err:
			p.notify()
		default:
		}
	})
	if err != nil {
		return err
	}
	run.stop = stop
	p.active = run
	return nil
}

func (p *Playback) Stop() {
	if p.active != nil {
		run := p.active
		p.active = nil
		run.stop()
	}
}

func (p *Playback) Remove(id int) error {
	if p.ActiveID() == id {
		p.Stop()
	}
	return p.library.Remove(id)
}

// Finished consumes completion for the current sound. A wake from an earlier
// sound cannot finish its replacement because each run owns its result channel.
func (p *Playback) Finished() (library.Sound, error, bool) {
	if p.active != nil {
		select {
		case err := <-p.active.done:
			sound := p.active.sound
			p.Stop()
			return sound, err, true
		default:
		}
	}
	return library.Sound{}, nil, false
}
