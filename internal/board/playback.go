package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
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
	Paused      bool
	CanPause    bool
	HasPlayback bool
}

type Playback struct {
	ctx      context.Context
	library  *library.Library
	output   StartFile
	notify   func()
	runs     []*playbackRun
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
	var state PlaybackState
	for _, run := range p.runs {
		state.HasPlayback = true
		if run.preview {
			continue
		}
		if run.canPause() {
			state.Paused = (!state.CanPause || state.Paused) && run.paused
			state.CanPause = true
		}
	}
	return state
}

func (run *playbackRun) canPause() bool {
	return run.pending != nil || run.output.SetPaused != nil
}

func (p *Playback) SoundState(id int) PlaybackState {
	for _, run := range p.runs {
		if !run.preview && run.sound.ID == id {
			return PlaybackState{Paused: run.paused, CanPause: run.canPause(), HasPlayback: true}
		}
	}
	return PlaybackState{}
}

func (p *Playback) TogglePause() error {
	paused := !p.State().Paused
	var result error
	available := false
	for _, run := range p.runs {
		if run.preview || !run.canPause() {
			continue
		}
		available = true
		if run.paused == paused {
			continue
		}
		if run.output.SetPaused != nil {
			if err := run.output.SetPaused(paused); err != nil {
				result = errors.Join(result, err)
				continue
			}
		}
		run.paused = paused
	}
	if !available {
		return i18n.Msg("error_pause_unavailable")
	}
	return result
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

// Start adds a sound to the board, restarting its previous run if needed.
func (p *Playback) Start(sound library.Sound, start func(func(error)) (Output, error)) error {
	p.stopMatching(sound.ID, false)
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
	p.runs = append(p.runs, run)
	return nil
}

func (p *Playback) Stop() {
	for len(p.runs) > 0 {
		p.stopRun(len(p.runs) - 1)
	}
}

func (p *Playback) stopMatching(id int, preview bool) {
	for i := len(p.runs) - 1; i >= 0; i-- {
		run := p.runs[i]
		if run.preview == preview && (preview || run.sound.ID == id) {
			p.stopRun(i)
		}
	}
}

func (p *Playback) stopRun(i int) {
	run := p.runs[i]
	p.runs = slices.Delete(p.runs, i, i+1)
	if run.pending != nil {
		run.pending.cancel()
		<-run.pending.finished
	}
	if run.output.Stop != nil {
		run.output.Stop()
	}
}

func (p *Playback) Remove(id int) error {
	p.stopMatching(id, false)
	return p.library.Remove(id)
}

type Completion struct {
	Sound   library.Sound
	Err     error
	Preview bool
}

// Finished consumes available results on the owning event loop. Each run owns
// its result channel, so a late callback cannot end another run.
func (p *Playback) Finished() []Completion {
	var finished []Completion
	for i := 0; i < len(p.runs); {
		run := p.runs[i]
		p.pollPreparation(run)
		select {
		case err := <-run.done:
			finished = append(finished, Completion{Sound: run.sound, Err: err, Preview: run.preview})
			p.stopRun(i)
		default:
			i++
		}
	}
	return finished
}
