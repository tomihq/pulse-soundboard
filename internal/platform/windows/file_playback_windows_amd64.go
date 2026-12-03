package windows

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
	"github.com/tomihq/live-engine-soundboard/internal/board"
)

var sendMCIString = syscall.NewLazyDLL("winmm.dll").NewProc("mciSendStringW")

// StartFile plays compatible WAV files through WASAPI and falls back to MCI.
func StartFile(_ context.Context, path string, gain float64, done func(error)) (board.Output, error) {
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		if clip, err := audio.LoadWAV(path); err == nil {
			worker, err := startWorker(clip, float32(gain), false, done, func() { done(nil) })
			if err == nil {
				accepted, err := worker.Play()
				if accepted && err == nil {
					return board.Output{Stop: func() { _ = worker.Close() }, SetPaused: worker.SetPaused}, nil
				}
				_ = worker.Close()
				if err != nil {
					return board.Output{}, err
				}
				return board.Output{}, errors.New("WASAPI playback command was not accepted")
			}
		}
	}
	if err := openMCIFile(path, gain, func(command string) error { return mci(command, 0) }); err != nil {
		return board.Output{}, err
	}
	window, err := newMCINotifier(done)
	if err != nil {
		_ = mci("close pulse_sound", 0)
		return board.Output{}, err
	}
	closeFile := func() {
		_ = mci("close pulse_sound", 0)
		destroyMCIWindow(window)
	}
	if err := mci("play pulse_sound notify", window); err != nil {
		closeFile()
		return board.Output{}, err
	}
	return board.Output{
		Stop: closeFile,
		SetPaused: func(paused bool) error {
			if paused {
				return mci("pause pulse_sound", 0)
			}
			return mci("resume pulse_sound", 0)
		},
	}, nil
}

func mci(command string, window uintptr) error {
	text, err := syscall.UTF16PtrFromString(command)
	if err != nil {
		return err
	}
	code, _, _ := sendMCIString.Call(uintptr(unsafe.Pointer(text)), 0, 0, window)
	if code != 0 {
		name, _, _ := strings.Cut(command, " ")
		return fmt.Errorf("MCI %s: error %#x", name, code)
	}
	return nil
}
