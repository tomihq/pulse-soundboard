package windows

import (
	"reflect"
	"testing"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type testStream struct {
	queued uint32
	last   []float32
	starts int
	stops  int
}

func (*testStream) capacity() uint32 { return 2 }

func (s *testStream) padding() (uint32, error) { return s.queued, nil }

func (s *testStream) write(samples []float32) error {
	s.queued += uint32(len(samples) / playback.Channels)
	s.last = samples
	return nil
}

func (s *testStream) start() error {
	s.starts++
	return nil
}

func (s *testStream) stop() error {
	s.stops++
	s.queued = 0
	return nil
}

func (s *testStream) pause() error { return nil }

func TestPlayerDrainsBeforeStoppingAndCanRestart(t *testing.T) {
	s := &testStream{}
	clip, err := playback.NewClip([]float32{1, 1, 2, 2, 3, 3})
	if err != nil {
		t.Fatal(err)
	}
	p := player{stream: s, cursor: clip.Cursor()}
	if p.running || s.starts != 0 {
		t.Fatal("player must initialize stopped")
	}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	if !p.running || s.starts != 1 || s.queued != 2 {
		t.Fatalf("start must prefill the endpoint: %+v", s)
	}
	s.queued = 1
	if err := p.onRenderEvent(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.last, []float32{3, 3}) {
		t.Fatalf("tail packet: %v", s.last)
	}
	s.queued = 1
	if err := p.onRenderEvent(); err != nil {
		t.Fatal(err)
	}
	if !p.running || s.stops != 0 {
		t.Fatal("player stopped with audio still queued")
	}
	s.queued = 0
	if err := p.onRenderEvent(); err != nil {
		t.Fatal(err)
	}
	if p.running || s.stops != 1 {
		t.Fatal("empty stream must stop")
	}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	if s.starts != 2 || !reflect.DeepEqual(s.last, []float32{1, 1, 2, 2}) {
		t.Fatalf("play must restart from the beginning: %+v", s)
	}
}

func TestPlayerRetriggerAndExplicitStop(t *testing.T) {
	s := &testStream{}
	clip, err := playback.NewClip([]float32{1, 1, 2, 2, 3, 3})
	if err != nil {
		t.Fatal(err)
	}
	p := player{stream: s, cursor: clip.Cursor()}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	s.queued = 1
	if err := p.onRenderEvent(); err != nil {
		t.Fatal(err)
	}
	if s.starts != 1 || !reflect.DeepEqual(s.last, []float32{1, 1}) {
		t.Fatalf("retrigger must restart the clip without starting the running stream again: %+v", s)
	}
	for range 2 {
		if err := p.stop(); err != nil {
			t.Fatal(err)
		}
	}
	if p.running || s.stops != 1 || s.queued != 0 {
		t.Fatalf("stop must discard pending audio exactly once: %+v", s)
	}
}

func TestRenderPathAllocations(t *testing.T) {
	s := &testStream{}
	p := player{stream: s, cursor: playback.Tone().Cursor(), running: true}
	allocs := testing.AllocsPerRun(100, func() {
		p.cursor.Rewind()
		s.queued = 0
		if err := p.onRenderEvent(); err != nil {
			t.Fatal(err)
		}
	})
	if allocs != 0 {
		t.Fatalf("rendering allocated %.2f times per event", allocs)
	}
}

func TestPausePreservesQueuedAudioAndResumeRestartsDevice(t *testing.T) {
	clip, err := playback.NewClip(make([]float32, 32))
	if err != nil {
		t.Fatal(err)
	}
	stream := &testStream{}
	p := player{stream: stream, cursor: clip.Cursor()}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	queued := stream.queued
	if err := p.setPaused(true); err != nil || !p.paused || p.running || stream.queued != queued {
		t.Fatalf("pause changed the buffer: %+v, %+v, %v", p, stream, err)
	}
	if err := p.setPaused(false); err != nil || p.paused || !p.running || stream.starts != 2 || stream.queued != queued {
		t.Fatalf("resume changed the buffer: %+v, %+v, %v", p, stream, err)
	}
}

func TestLoopRepeatsInsideOneRenderBuffer(t *testing.T) {
	clip, err := playback.NewClip([]float32{.5, -.5})
	if err != nil {
		t.Fatal(err)
	}
	stream := &testStream{}
	p := player{stream: stream, cursor: clip.Cursor(), repeat: make([]float32, 4)}
	if err := p.play(); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(stream.last, []float32{.5, -.5, .5, -.5}) {
		t.Fatalf("loop did not fill the render buffer: %v", stream.last)
	}
	stream.queued = 0
	if err := p.onRenderEvent(); err != nil || !p.running {
		t.Fatalf("loop failed: %v", err)
	}
}
