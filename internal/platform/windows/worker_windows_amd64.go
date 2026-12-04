package windows

import (
	"errors"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

type command struct {
	play        bool
	paused      bool
	pauseResult chan error
	requested   time.Time
}

type counters struct {
	starts       atomic.Uint64
	stops        atomic.Uint64
	renderEvents atomic.Uint64
	lastStart    atomic.Int64
}

// Stats are cumulative. Start latency ends when WASAPI Start returns.
type Stats struct {
	Starts, Stops, RenderEvents uint64
	LastStart                   time.Duration
}

// Worker owns a WASAPI stream. Call Play, Stop and Close from the message thread.
type Worker struct {
	wake     syscall.Handle
	commands chan command
	quit     chan struct{}
	done     chan error
	exited   chan struct{}
	stats    *counters
}

func StartWorker(clip playback.Clip, diagnostics bool, onFailure func()) (*Worker, error) {
	return startWorker(clip, 1, diagnostics, func(error) {
		if onFailure != nil {
			onFailure()
		}
	}, nil)
}

func startWorker(clip playback.Clip, gain float32, diagnostics bool, onFailure func(error), onDrain func(), loop ...bool) (*Worker, error) {
	if clip.Frames() == 0 {
		return nil, errors.New("expected non-empty stereo PCM")
	}
	wake, err := NewEvent()
	if err != nil {
		return nil, err
	}
	w := &Worker{
		wake:     wake,
		commands: make(chan command, 16),
		quit:     make(chan struct{}),
		done:     make(chan error, 1),
		exited:   make(chan struct{}),
	}
	if diagnostics {
		w.stats = &counters{}
	}

	ready := make(chan struct{})
	go func() {
		defer close(w.exited)
		err := w.run(clip, gain, ready, onDrain, len(loop) > 0 && loop[0])
		if err != nil && onFailure != nil {
			select {
			case <-ready:
				onFailure(err)
			default: // StartWorker reports initialization errors directly.
			}
		}
		w.done <- err
	}()
	select {
	case <-ready:
		return w, nil
	case err := <-w.done:
		syscall.CloseHandle(wake)
		return nil, err
	}
}

func (w *Worker) Play() (bool, error) {
	cmd := command{play: true}
	if w.stats != nil {
		cmd.requested = time.Now()
	}
	return w.send(cmd)
}

func (w *Worker) Stop() (bool, error) {
	return w.send(command{})
}

func (w *Worker) SetPaused(paused bool) error {
	result := make(chan error, 1)
	accepted, err := w.send(command{paused: paused, pauseResult: result})
	if err != nil {
		return err
	}
	if !accepted {
		return errors.New("audio command queue is full")
	}
	select {
	case err := <-result:
		return err
	case <-w.exited:
		return errors.New("audio worker has stopped")
	}
}

func (w *Worker) send(cmd command) (bool, error) {
	select {
	case w.commands <- cmd:
		return true, Signal(w.wake)
	default:
		return false, nil
	}
}

func (w *Worker) Snapshot() Stats {
	if w.stats == nil {
		return Stats{}
	}
	return Stats{
		Starts:       w.stats.starts.Load(),
		Stops:        w.stats.stops.Load(),
		RenderEvents: w.stats.renderEvents.Load(),
		LastStart:    time.Duration(w.stats.lastStart.Load()),
	}
}

func (w *Worker) Close() error {
	close(w.quit)
	if err := Signal(w.wake); err != nil {
		return err
	}
	err := <-w.done
	return errors.Join(err, syscall.CloseHandle(w.wake))
}

func (w *Worker) run(clip playback.Clip, gain float32, ready chan<- struct{}, onDrain func(), loop bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	result, _, _ := coInitializeEx.Call(0, 0) // COINIT_MULTITHREADED
	if err := checkHRESULT("initialize WASAPI worker COM apartment", result); err != nil {
		return err
	}
	defer coUninitialize.Call()

	renderEvent, err := NewEvent()
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(renderEvent)

	stream, err := openDefaultStream(renderEvent, gain)
	if err != nil {
		return err
	}
	defer stream.close()

	p := player{stream: stream, cursor: clip.Cursor()}
	if loop {
		p.repeat = make([]float32, int(stream.capacity())*playback.Channels)
	}
	events := [...]syscall.Handle{w.wake, renderEvent}
	close(ready)
	for {
		waitSet := events[:1]
		if p.running {
			waitSet = events[:]
		}
		index, err := Wait(waitSet)
		if err != nil {
			return err
		}
		if index == 1 {
			if w.stats != nil {
				w.stats.renderEvents.Add(1)
			}
			if err := p.onRenderEvent(); err != nil {
				return err
			}
			if !p.running {
				if w.stats != nil {
					w.stats.stops.Add(1)
				}
				if onDrain != nil {
					onDrain()
				}
			}
			continue
		}

		select {
		case <-w.quit:
			return p.stop()
		default:
		}
		// Drain the commands covered by this auto-reset signal. Additional sends
		// signal the event again and will be handled on the next iteration.
		for pending := len(w.commands); pending > 0; pending-- {
			if err := w.apply(&p, <-w.commands); err != nil {
				return err
			}
		}
	}
}

func (w *Worker) apply(p *player, cmd command) error {
	if cmd.pauseResult != nil {
		cmd.pauseResult <- p.setPaused(cmd.paused)
		return nil
	}
	wasRunning := p.running
	if cmd.play {
		if err := p.play(); err != nil {
			return err
		}
		if !wasRunning && w.stats != nil {
			w.stats.lastStart.Store(int64(time.Since(cmd.requested)))
			w.stats.starts.Add(1)
		}
		return nil
	}
	if err := p.stop(); err != nil {
		return err
	}
	if wasRunning && w.stats != nil {
		w.stats.stops.Add(1)
	}
	return nil
}
