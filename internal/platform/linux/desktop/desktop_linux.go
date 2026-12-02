//go:build linux && cgo

package desktop

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>
#include "view.h"
*/
import "C"

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"runtime"
	"runtime/cgo"
	"strings"
	"sync"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/platform/linux"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
)

//go:embed style.css
var style string

type board struct {
	ctx     context.Context
	view    *C.BoardView
	library *library.Library
	player  *linux.Player
	active  *playbackRun
	workers sync.WaitGroup
}

type playbackRun struct {
	sound  library.Sound
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Run owns GTK on its calling thread until the window is closed.
func Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	css := C.CString(style)
	ready := C.board_init(css)
	C.free(unsafe.Pointer(css))
	if ready == 0 {
		return errors.New("no se pudo abrir GTK: iniciá el soundboard desde una sesión gráfica")
	}

	player, err := linux.NewPlayer(playback.Clip{})
	if err != nil {
		return startError(err)
	}
	lib, lock, err := linux.OpenLibrary()
	if err != nil {
		return startError(err)
	}
	defer lock.Close()

	b := &board{ctx: ctx, library: lib, player: player}
	handle := cgo.NewHandle(b)
	defer handle.Delete()
	b.view = C.board_new(C.uintptr_t(handle))
	if b.view == nil {
		return startError(errors.New("no se pudo iniciar la notificación de audio"))
	}
	defer C.board_free(b.view)

	signalHandled := make(chan struct{})
	stopSignal := context.AfterFunc(ctx, func() {
		C.board_notify(b.view)
		close(signalHandled)
	})
	defer func() {
		if !stopSignal() {
			<-signalHandled
		}
	}()

	b.showSounds()
	C.board_run(b.view)
	b.stop()
	b.workers.Wait() // The eventfd stays valid until all completion notifications have finished.
	return nil
}

func startError(err error) error {
	message := C.CString(err.Error())
	C.board_start_error(message)
	C.free(unsafe.Pointer(message))
	return err
}

func (b *board) showSounds() {
	sounds := b.library.Sounds()
	C.board_clear_slots(b.view)
	for _, sound := range sounds {
		name, shortcut := C.CString(sound.Name), C.CString(sound.Key)
		C.board_add_slot(b.view, C.int64_t(sound.ID), name, shortcut)
		C.free(unsafe.Pointer(name))
		C.free(unsafe.Pointer(shortcut))
	}
	var hasSlots C.int
	if len(sounds) > 0 {
		hasSlots = 1
	}
	C.board_show_slots(b.view, hasSlots)
}

func (b *board) status(message string, err error) {
	var id C.int64_t
	if b.active != nil {
		id = C.int64_t(b.active.sound.ID)
	}
	var isError C.int
	if err != nil {
		isError = 1
		message += ": " + err.Error()
	}
	text := C.CString(message)
	C.board_status(b.view, id, text, isError)
	C.free(unsafe.Pointer(text))
}

func (b *board) importAudio(path string) {
	sound, err := b.library.Add(path)
	if err != nil {
		b.status("No se pudo importar el audio", err)
		return
	}
	b.showSounds()
	b.status("Importado: "+sound.Name, nil)
}

func (b *board) bind(id int, key string) {
	sound, ok := b.library.Find(id)
	if !ok {
		return
	}
	sound.Key = strings.ToLower(key)
	if err := b.library.Update(sound); err != nil {
		b.status("No se pudo guardar la tecla", err)
		return
	}
	b.showSounds()
	if sound.Key == "" {
		b.status("Tecla quitada de "+sound.Name, nil)
	} else {
		b.status(fmt.Sprintf("Tecla %s asignada a %s", strings.ToUpper(sound.Key), sound.Name), nil)
	}
}

func (b *board) play(sound library.Sound) {
	path := b.library.Path(sound)
	if _, err := os.Stat(path); err != nil {
		b.status("No se pudo abrir "+sound.Name, err)
		return
	}
	b.stop()
	ctx, cancel := context.WithCancel(b.ctx)
	run := &playbackRun{sound: sound, cancel: cancel, done: make(chan struct{})}
	b.active = run
	b.workers.Add(1)
	go func() {
		defer b.workers.Done()
		run.err = b.player.PlayFile(ctx, path, sound.Volume)
		close(run.done)
		C.board_notify(b.view)
	}()
	b.status("Reproduciendo: "+sound.Name, nil)
}

func (b *board) stop() {
	if b.active != nil {
		b.active.cancel()
		<-b.active.done
		b.active = nil
	}
}

//export boardGoAction
func boardGoAction(handle C.uintptr_t, action C.int, id C.int64_t, text *C.char) {
	b := cgo.Handle(handle).Value().(*board)
	switch action {
	case C.BOARD_IMPORT:
		b.importAudio(C.GoString(text))
	case C.BOARD_BIND:
		b.bind(int(id), C.GoString(text))
	case C.BOARD_PLAY:
		if sound, ok := b.library.Find(int(id)); ok {
			b.play(sound)
		}
	case C.BOARD_STOP:
		b.stop()
		b.status("Detenido", nil)
	}
}

//export boardGoKey
func boardGoKey(handle C.uintptr_t, key C.uint) C.int {
	b := cgo.Handle(handle).Value().(*board)
	if sound, ok := b.library.ByKey(string(rune(key))); ok {
		b.play(sound)
		return 1
	}
	return 0
}

//export boardGoWake
func boardGoWake(handle C.uintptr_t) {
	b := cgo.Handle(handle).Value().(*board)
	if b.ctx.Err() != nil {
		C.board_quit()
		return
	}
	run := b.active
	if run == nil {
		return
	}
	select {
	case <-run.done:
		run.cancel()
		b.active = nil
		if run.err != nil {
			b.status("Falló la reproducción de "+run.sound.Name, run.err)
		} else {
			b.status("Listo", nil)
		}
	default:
	}
}
