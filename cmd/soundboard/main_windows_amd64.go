package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"runtime"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/hotkeys"
)

const (
	playID = iota + 1
	stopID
	statsID
)

func main() {
	wav := flag.String("wav", "", "48 kHz mono or stereo PCM16 WAV file (defaults to a test tone)")
	diagnostics := flag.Bool("diagnostics", false, "enable render counters and the Ctrl+Alt+F11 shortcut")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}

	if err := run(*wav, *diagnostics); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(wav string, diagnostics bool) (runErr error) {
	var clip []float32
	if wav == "" {
		clip = audio.Tone()
	} else {
		var err error
		clip, err = audio.LoadWAV(wav)
		if err != nil {
			return fmt.Errorf("load clip: %w", err)
		}
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	threadID := hotkeys.NewQueue()
	removeHandler, err := hotkeys.QuitOnInterrupt(threadID)
	if err != nil {
		return err
	}
	defer removeHandler()

	type binding struct {
		id, key uintptr
		label   string
	}
	bindings := []binding{
		{playID, hotkeys.F9, "Ctrl+Alt+F9"},
		{stopID, hotkeys.F10, "Ctrl+Alt+F10"},
	}
	if diagnostics {
		bindings = append(bindings, binding{statsID, hotkeys.F11, "Ctrl+Alt+F11"})
	}
	for _, binding := range bindings {
		if err := hotkeys.Register(binding.id, hotkeys.Control|hotkeys.Alt, binding.key); err != nil {
			return fmt.Errorf("%s: %w", binding.label, err)
		}
		defer hotkeys.Unregister(binding.id)
	}

	worker, err := audio.StartWorker(clip, diagnostics, func() { hotkeys.Quit(threadID) })
	if err != nil {
		return err
	}
	defer func() { runErr = errors.Join(runErr, worker.Close()) }()
	fmt.Printf("Live Engine Soundboard probe (PID %d)\n", os.Getpid())
	fmt.Println("Ctrl+Alt+F9 plays. Ctrl+Alt+F10 stops. Ctrl+C in this console quits.")
	if diagnostics {
		fmt.Println("Ctrl+Alt+F11 prints the diagnostic counters.")
	}

	return hotkeys.Loop(func(id uintptr) error {
		var accepted bool
		var err error
		switch id {
		case playID:
			accepted, err = worker.Play()
		case stopID:
			accepted, err = worker.Stop()
		case statsID:
			stats := worker.Snapshot()
			fmt.Printf("starts=%d stops=%d render_events=%d last_start=%s\n",
				stats.Starts, stats.Stops, stats.RenderEvents, stats.LastStart)
			return nil
		default:
			return nil
		}
		if !accepted {
			fmt.Fprintln(os.Stderr, "Audio command queue full. Try the shortcut again.")
		}
		return err
	})
}
