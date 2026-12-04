//go:build linux && cgo

package desktop

/*
#include <stdlib.h>
#include "view.h"
*/
import "C"

import (
	"os/exec"
	"runtime/cgo"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/update"
)

func (b *board) pollUpdate() {
	if b.updater != nil && b.updater.Poll(b.playback.State().HasPlayback) {
		b.syncUpdate()
	}
}

func (b *board) syncUpdate() {
	if b.updater == nil {
		return
	}
	lang := b.settings.Language
	label, highlight, enabled := b.updater.Settings(lang)
	v := b.updater.View(lang)
	strings := []string{label, v.Title, v.Body, v.Primary, v.Secondary, v.Skip, v.Icon}
	labels := make([]*C.char, len(strings))
	for i, value := range strings {
		labels[i] = C.CString(value)
		defer C.free(unsafe.Pointer(labels[i]))
	}
	C.board_update(b.view, labels[0], boolInt(highlight), boolInt(enabled), boolInt(b.updater.IsOpen()),
		boolInt(v.Phase == update.Downloading), labels[1], labels[2], labels[3], labels[4], labels[5], labels[6], C.double(v.Fraction))
	if b.updater.ShouldClose() {
		C.board_quit()
	}
}

//export boardGoUpdate
func boardGoUpdate(handle C.uintptr_t, action C.int) {
	b := cgo.Handle(handle).Value().(*board)
	if b.updater == nil {
		return
	}
	switch action {
	case 0:
		b.updater.Open()
	case -1:
		b.updater.Dismiss()
	case C.int(update.Primary):
		if b.updater.View(b.settings.Language).Phase == update.Confirming {
			b.updater.ConfirmRestart(b.playback.State().HasPlayback)
		} else {
			b.updater.Act(update.Primary)
		}
	default:
		b.updater.Act(update.Action(action))
	}
	if url := b.updater.TakeURL(); url != "" {
		cmd := exec.Command("xdg-open", url)
		if cmd.Start() == nil {
			go func() { _ = cmd.Wait() }()
		}
	}
	b.syncUpdate()
}

//export boardGoSyncUpdate
func boardGoSyncUpdate(handle C.uintptr_t) {
	cgo.Handle(handle).Value().(*board).syncUpdate()
}
