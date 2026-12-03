package windows

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
)

var sendMCIString = syscall.NewLazyDLL("winmm.dll").NewProc("mciSendStringW")

// StartFile plays compatible WAV files through WASAPI and falls back to MCI.
func StartFile(_ context.Context, path string, _ int, done func(error)) (func(), error) {
	if strings.EqualFold(filepath.Ext(path), ".wav") {
		if clip, err := audio.LoadWAV(path); err == nil {
			worker, err := startWorker(clip, false, done, func() { done(nil) })
			if err == nil {
				accepted, err := worker.Play()
				if accepted && err == nil {
					return func() { _ = worker.Close() }, nil
				}
				_ = worker.Close()
				if err != nil {
					return nil, err
				}
				return nil, fmt.Errorf("WASAPI playback command was not accepted")
			}
		}
	}
	if err := mci(fmt.Sprintf(`open "%s" alias pulse_sound`, path)); err != nil {
		return nil, err
	}
	closeFile := func() { _ = mci("close pulse_sound") }
	if err := mci("play pulse_sound"); err != nil {
		closeFile()
		return nil, err
	}
	return closeFile, nil
}

func mci(command string) error {
	text, err := syscall.UTF16PtrFromString(command)
	if err != nil {
		return err
	}
	code, _, _ := sendMCIString.Call(uintptr(unsafe.Pointer(text)), 0, 0, 0)
	if code != 0 {
		name, _, _ := strings.Cut(command, " ")
		return fmt.Errorf("MCI %s: error %#x", name, code)
	}
	return nil
}
