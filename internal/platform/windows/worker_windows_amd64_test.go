package windows

import (
	"os"
	"testing"
	"time"

	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

// Requires an enabled default playback endpoint on a real Windows system.
func TestWASAPIIdle(t *testing.T) {
	if os.Getenv("SOUNDBOARD_TEST_WASAPI") != "1" {
		t.Skip("set SOUNDBOARD_TEST_WASAPI=1 on Windows with an audio endpoint")
	}
	failed := make(chan struct{})
	w, err := StartWorker(playback.Tone(), true, func() { close(failed) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})

	checkIdle := func(label string) {
		t.Helper()
		initial := w.Snapshot()
		time.Sleep(500 * time.Millisecond)
		if final := w.Snapshot(); final != initial {
			t.Fatalf("%s changed while idle: %+v -> %+v", label, initial, final)
		}
	}

	waitFor := func(condition func(Stats) bool) Stats {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-failed:
				t.Fatal("audio worker failed")
			default:
			}
			if current := w.Snapshot(); condition(current) {
				return current
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("audio state did not arrive: %+v", w.Snapshot())
		return Stats{}
	}

	checkIdle("initial stream")
	if stats := w.Snapshot(); stats != (Stats{}) {
		t.Fatalf("initial stream already processed audio: %+v", stats)
	}

	for expected := uint64(1); expected <= 2; expected++ {
		before := w.Snapshot()
		if accepted, err := w.Play(); err != nil || !accepted {
			t.Fatalf("play accepted=%v, err=%v", accepted, err)
		}
		stats := waitFor(func(s Stats) bool { return s.Stops == expected })
		if stats.Starts != expected || stats.RenderEvents <= before.RenderEvents {
			t.Fatalf("expected a start and render activity before stopping: %+v", stats)
		}
		checkIdle("after natural drain")
	}

	if accepted, err := w.Play(); err != nil || !accepted {
		t.Fatalf("play accepted=%v, err=%v", accepted, err)
	}
	// Commands are FIFO, so Stop exercises the explicit stop path before drain.
	if accepted, err := w.Stop(); err != nil || !accepted {
		t.Fatalf("stop accepted=%v, err=%v", accepted, err)
	}
	stats := waitFor(func(s Stats) bool { return s.Stops == 3 })
	if stats.Starts != 3 {
		t.Fatalf("expected a start before explicit stop: %+v", stats)
	}
	checkIdle("after explicit stop")
}
