package board

import (
	"context"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type StartPrepared func(context.Context, playback.Clip, float64, bool, func(error)) (Output, error)

type preparedClip struct {
	path   string
	region library.Region
	clip   playback.Clip
}

type preparation struct {
	path     string
	cancel   context.CancelFunc
	finished chan struct{}
	clip     playback.Clip
	gain     float64
	err      error
}

func (p *Playback) prepare(sound library.Sound, path string, gain float64, preview bool) error {
	if p.prepared == nil {
		return i18n.Msg("error_editor_output")
	}
	p.stopMatching(sound.ID, preview)
	ctx, cancel := context.WithCancel(p.ctx)
	job := &preparation{cancel: cancel, finished: make(chan struct{}), gain: gain, path: path}
	p.runs = append(p.runs, &playbackRun{sound: sound, pending: job, preview: preview, done: make(chan error, 1)})
	if p.cached.path == path && p.cached.region == sound.Region {
		job.clip = p.cached.clip
		close(job.finished)
		p.notify()
		return nil
	}
	p.jobs.Add(1)
	go func() {
		defer p.jobs.Done()
		job.clip, job.err = audio.Prepare(ctx, path, sound.Region)
		close(job.finished)
		p.notify()
	}()
	return nil
}

func (p *Playback) pollPreparation(run *playbackRun) {
	job := run.pending
	if job == nil {
		return
	}
	select {
	case <-job.finished:
	default:
		return
	}
	run.pending = nil
	job.cancel()
	err := job.err
	if err == nil {
		if job.clip.Frames() <= playback.SampleRate*20 {
			p.cached = preparedClip{path: job.path, region: run.sound.Region, clip: job.clip}
		}
		run.output, err = p.prepared(p.ctx, job.clip, job.gain, run.sound.Loop, func(err error) {
			select {
			case run.done <- err:
				p.notify()
			default:
			}
		})
	}
	if err == nil && run.paused {
		if run.output.SetPaused == nil {
			run.paused = false
		} else {
			err = run.output.SetPaused(true)
		}
	}
	if err != nil {
		select {
		case run.done <- err:
		default:
		}
	}
}

type Editor struct {
	Sound  library.Sound
	Wave   audio.Waveform
	Err    error
	path   string
	cancel context.CancelFunc
	ready  chan struct{}
}

func (p *Playback) OpenEditor(sound library.Sound) {
	p.CloseEditor()
	ctx, cancel := context.WithCancel(p.ctx)
	e := &Editor{Sound: sound, path: p.library.Path(sound), cancel: cancel, ready: make(chan struct{})}
	p.editor = e
	if wave, ok := p.waves[e.path]; ok {
		e.Wave = wave
		close(e.ready)
	} else {
		p.jobs.Add(1)
		go func() {
			defer p.jobs.Done()
			e.Wave, e.Err = audio.Analyze(ctx, e.path)
			close(e.ready)
			p.notify()
		}()
	}
}

func (p *Playback) EditorResult() (*Editor, bool) {
	e := p.editor
	if e == nil {
		return nil, false
	}
	select {
	case <-e.ready:
	default:
		return nil, false
	}
	if e.Err == nil {
		if p.waves == nil {
			p.waves = make(map[string]audio.Waveform)
		}
		if _, exists := p.waves[e.path]; !exists && len(p.waves) >= 64 {
			clear(p.waves)
		}
		p.waves[e.path] = e.Wave
	}
	return e, true
}

func (p *Playback) CloseEditor() {
	if p.editor != nil {
		p.editor.cancel()
		<-p.editor.ready
		p.editor = nil
	}
	p.StopPreview()
}

func (p *Playback) Preview(region library.Region, volume int) error {
	e, ready := p.EditorResult()
	if !ready {
		return i18n.Msg("error_editor_analyzing")
	}
	if e.Err != nil {
		return e.Err
	}
	if _, err := region.Bounds(e.Wave.Duration); err != nil {
		return err
	}
	sound := e.Sound
	sound.Region = region
	return p.prepare(sound, e.path, library.EffectiveGain(p.library.MasterVolume(), volume), true)
}

func (p *Playback) SaveEditor(name string, volume int, region library.Region) (library.Sound, error) {
	if p.editor == nil {
		return library.Sound{}, i18n.Msg("error_editor_closed")
	}
	duration := 0
	if e, ready := p.EditorResult(); ready && e.Err == nil {
		duration = e.Wave.Duration
	}
	return p.library.EditRegion(p.editor.Sound.ID, name, volume, region, duration)
}

func (p *Playback) Shutdown() { p.CloseEditor(); p.Stop(); p.jobs.Wait() }

func (p *Playback) Previewing() bool {
	for _, run := range p.runs {
		if run.preview {
			return true
		}
	}
	return false
}

func (p *Playback) StopPreview() { p.stopMatching(0, true) }
