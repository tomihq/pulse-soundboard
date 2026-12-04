package board

import (
	"context"
	"errors"
	"fmt"
	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"sync"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

// Output holds the controls of a single native playback run. Stop waits for
// any completion callback to finish before releasing the output.
type Output struct {
	Stop      func()
	SetPaused func(bool) error
}

type StartFile func(context.Context, string, float64, func(error)) (Output, error)

type PlaybackState struct {
	ActiveID int
	Paused   bool
	CanPause bool
}

type Playback struct {
	ctx      context.Context
	library  *library.Library
	output   StartFile
	notify   func()
	active   *playbackRun
	prepared StartPrepared
	editor   *Editor
	waves    map[string]audio.Waveform
	cached   preparedClip
	jobs     sync.WaitGroup
}

type playbackRun struct {
	sound   library.Sound
	output  Output
	paused  bool
	done    chan error
	pending *preparation
	preview bool
}

// NewPlayback creates playback state for one event loop. The output can report
// completion from a background thread. Notify wakes the owning event loop.
func NewPlayback(ctx context.Context, lib *library.Library, output StartFile, notify func(), prepared ...StartPrepared) *Playback {
	p := &Playback{ctx: ctx, library: lib, output: output, notify: notify}
	if len(prepared) > 0 {
		p.prepared = prepared[0]
	}
	return p
}

func (p *Playback) State() PlaybackState {
	if p.active == nil {
		return PlaybackState{}
	}
	id := p.active.sound.ID
	if p.active.preview {
		id = 0
	}
	return PlaybackState{ActiveID: id, Paused: p.active.paused, CanPause: p.active.output.SetPaused != nil}
}

func (p *Playback) ActiveID() int { return p.State().ActiveID }

func (p *Playback) TogglePause() error {
	run := p.active
	if run == nil || run.output.SetPaused == nil {
		return errors.New("No hay una reproducción que se pueda pausar")
	}
	if err := run.output.SetPaused(!run.paused); err != nil {
		return err
	}
	run.paused = !run.paused
	return nil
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
	gain := library.EffectiveGain(p.library.MasterVolume(), sound.Volume)
	if sound.Region != (library.Region{}) {
		return p.prepare(sound, path, gain, false)
	}
	return p.Start(sound, func(done func(error)) (Output, error) {
		return p.output(p.ctx, path, gain, done)
	})
}

// Start replaces the current sound. The terminal uses this for the probe clip.
func (p *Playback) Start(sound library.Sound, start func(func(error)) (Output, error)) error {
	p.Stop()
	run := &playbackRun{sound: sound, done: make(chan error, 1)}
	output, err := start(func(err error) {
		select {
		case run.done <- err:
			p.notify()
		default:
		}
	})
	if err != nil {
		return err
	}
	run.output = output
	p.active = run
	return nil
}

func (p *Playback) Stop() {
	if p.active != nil {
		run := p.active
		p.active = nil
		if run.pending != nil {
			run.pending.cancel()
			<-run.pending.finished
		}
		if run.output.Stop != nil {
			run.output.Stop()
		}
	}
}

func (p *Playback) Remove(id int) error {
	if p.active != nil && p.active.sound.ID == id {
		p.Stop()
	}
	return p.library.Remove(id)
}

// Finished consumes completion for the current sound. A wake from an earlier
// sound cannot finish its replacement because each run owns its result channel.
func (p *Playback) Finished() (library.Sound, error, bool) {
	if p.active != nil {
		p.pollPreparation()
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
