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
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/cgo"
	"strconv"
	"sync"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/input"
	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/platform/linux"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
	"github.com/tomihq/live-engine-soundboard/internal/version"
)

//go:embed style.css
var style string

//go:embed icon.png
var iconPNG []byte

type board struct {
	ctx       context.Context
	view      *C.BoardView
	library   *library.Library
	player    *linux.Player
	active    *playbackRun
	workers   sync.WaitGroup
	capturing bool
	settings  library.Settings

	inputMu      sync.Mutex
	inputCancel  context.CancelFunc
	inputBackend input.Backend
	inputStatus  string
	keyEvents    chan input.KeyEvent
	backendErrs  chan string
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

	b := &board{
		ctx:         ctx,
		library:     lib,
		player:      player,
		settings:    lib.LoadSettings(),
		keyEvents:   make(chan input.KeyEvent, 32),
		backendErrs: make(chan string, 8),
	}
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
	cVer := C.CString(version.Version)
	cRepo := C.CString(version.RepoURL)
	C.board_set_app_info(b.view, cVer, cRepo)
	C.free(unsafe.Pointer(cVer))
	C.free(unsafe.Pointer(cRepo))
	if len(iconPNG) > 0 {
		C.board_set_icon(b.view, unsafe.Pointer(&iconPNG[0]), C.int(len(iconPNG)))
	}
	b.restartInput()
	b.pushSettingsToView()
	C.board_run(b.view)
	b.stopInput()
	b.stop()
	b.workers.Wait()
	return nil
}

func startError(err error) error {
	message := C.CString(err.Error())
	C.board_start_error(message)
	C.free(unsafe.Pointer(message))
	return err
}

func (b *board) showSounds() {
	C.board_clear_slots(b.view)
	sounds := b.library.Sounds()
	for _, sound := range sounds {
		b.addSlot(sound)
	}
	var hasSlots C.int
	if len(sounds) > 0 {
		hasSlots = 1
	}
	C.board_show_slots(b.view, hasSlots)
}

func (b *board) addSlot(sound library.Sound) {
	name := C.CString(sound.Name)
	shortcut := C.CString(library.FormatKey(sound.Key))
	C.board_add_slot(b.view, C.int64_t(sound.ID), name, shortcut)
	C.free(unsafe.Pointer(name))
	C.free(unsafe.Pointer(shortcut))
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

func (b *board) pushSettingsToView() {
	b.inputMu.Lock()
	st := b.inputStatus
	b.inputMu.Unlock()

	var enabled C.int
	if b.settings.GlobalHotkeys {
		enabled = 1
	}
	cBackend := C.CString(b.settings.InputBackend)
	cSort := C.CString(b.settings.SortMode)
	cAssets := C.CString(b.library.SoundsDir())
	cStatus := C.CString(st)
	C.board_set_settings_state(b.view, enabled, cBackend, cSort, cAssets, cStatus)
	C.free(unsafe.Pointer(cBackend))
	C.free(unsafe.Pointer(cSort))
	C.free(unsafe.Pointer(cAssets))
	C.free(unsafe.Pointer(cStatus))
}

func (b *board) stopInput() {
	b.inputMu.Lock()
	cancel := b.inputCancel
	b.inputCancel = nil
	b.inputBackend = nil
	b.inputMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (b *board) restartInput() {
	b.stopInput()
	if !b.settings.GlobalHotkeys {
		b.inputMu.Lock()
		b.inputStatus = "Desactivado (solo responde con la ventana enfocada)"
		b.inputMu.Unlock()
		b.pushSettingsToView()
		return
	}

	be := input.NewBackend(b.settings.InputBackend)
	inCtx, cancel := context.WithCancel(b.ctx)
	b.inputMu.Lock()
	b.inputCancel = cancel
	b.inputBackend = be
	b.inputStatus = fmt.Sprintf("Activo: %s", be.Name())
	b.inputMu.Unlock()

	b.syncBackendShortcuts()
	b.pushSettingsToView()

	b.workers.Add(1)
	go func() {
		defer b.workers.Done()
		err := be.Start(inCtx, func(ev input.KeyEvent) {
			select {
			case b.keyEvents <- ev:
				C.board_notify(b.view)
			default:
			}
		})
		if err != nil && inCtx.Err() == nil {
			select {
			case b.backendErrs <- fmt.Sprintf("Error en %s: %v", be.Name(), err):
				C.board_notify(b.view)
			default:
			}
		}
	}()
}

func (b *board) syncBackendShortcuts() {
	b.inputMu.Lock()
	be := b.inputBackend
	b.inputMu.Unlock()
	if be == nil {
		return
	}
	sounds := b.library.Sounds()
	bindings := make([]input.ShortcutBinding, 0, len(sounds))
	for _, s := range sounds {
		if s.Key != "" {
			bindings = append(bindings, input.ShortcutBinding{
				ID:          "sound-" + strconv.Itoa(s.ID),
				Shortcut:    s.Key,
				Description: "Reproducir " + s.Name,
			})
		}
	}
	go func() {
		_ = be.SyncShortcuts(bindings)
	}()
}

func (b *board) importAudio(paths []*C.char) bool {
	var imported int
	var lastName string
	var failures []error
	for _, file := range paths {
		if file == nil {
			failures = append(failures, errors.New("Solo se pueden importar archivos locales"))
			continue
		}
		path := C.GoString(file)
		sound, err := b.library.Add(path)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", filepath.Base(path), err))
			continue
		}
		b.addSlot(sound)
		imported++
		lastName = sound.Name
	}
	if imported == 0 {
		b.status("No se pudo importar audio", errors.Join(failures...))
		return false
	}
	if b.settings.SortMode != "manual" {
		_ = b.library.SortBy(b.settings.SortMode)
		b.showSounds()
	}
	b.syncBackendShortcuts()
	C.board_show_slots(b.view, 1)
	C.board_scroll_to_last(b.view)
	if len(failures) > 0 {
		b.status(fmt.Sprintf("Importados %d, omitidos %d", imported, len(failures)), errors.Join(failures...))
	} else if imported == 1 {
		b.status("Importado: "+lastName, nil)
	} else {
		b.status(fmt.Sprintf("Importados %d audios", imported), nil)
	}
	return true
}

func (b *board) bind(id int, key string) (string, error) {
	sound, ok := b.library.Find(id)
	if !ok {
		return "", errors.New("No se encontró el slot")
	}
	normalized := library.NormalizeKey(key)
	if key != "" && normalized == "" {
		return "", errors.New("Tecla o combinación no soportada")
	}
	if other, taken := b.library.ByKey(normalized); taken && other.ID != id {
		return "", fmt.Errorf("El atajo %s ya está asignado a %s", library.FormatKey(normalized), other.Name)
	}
	sound.Key = normalized
	if err := b.library.Update(sound); err != nil {
		return "", fmt.Errorf("No se pudo guardar la tecla: %w", err)
	}
	b.syncBackendShortcuts()
	if sound.Key == "" {
		b.status("Atajo quitado de "+sound.Name, nil)
		return "", nil
	}
	formatted := library.FormatKey(sound.Key)
	b.status(fmt.Sprintf("Atajo %s asignado a %s", formatted, sound.Name), nil)
	return formatted, nil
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

//export boardGoImport
func boardGoImport(handle C.uintptr_t, paths **C.char, count C.size_t) C.int {
	b := cgo.Handle(handle).Value().(*board)
	if b.importAudio(unsafe.Slice(paths, int(count))) {
		return 1
	}
	return 0
}

//export boardGoBind
func boardGoBind(handle C.uintptr_t, id C.int64_t, key *C.char, outFormatted **C.char) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	formatted, err := b.bind(int(id), C.GoString(key))
	if err != nil {
		return C.CString(err.Error())
	}
	*outFormatted = C.CString(formatted)
	return nil
}

//export boardGoSetCapturing
func boardGoSetCapturing(handle C.uintptr_t, capturing C.int) {
	b := cgo.Handle(handle).Value().(*board)
	b.capturing = capturing != 0
}

//export boardGoSaveSettings
func boardGoSaveSettings(handle C.uintptr_t, globalEnabled C.int, backendMode *C.char, sortMode *C.char) {
	b := cgo.Handle(handle).Value().(*board)
	prevGlobal := b.settings.GlobalHotkeys
	prevBackend := b.settings.InputBackend
	prevSort := b.settings.SortMode

	b.settings.GlobalHotkeys = globalEnabled != 0
	b.settings.InputBackend = C.GoString(backendMode)
	b.settings.SortMode = C.GoString(sortMode)
	if err := b.library.SaveSettings(b.settings); err != nil {
		b.status("No se pudieron guardar los ajustes", err)
		return
	}
	if b.settings.SortMode != prevSort && b.settings.SortMode != "manual" {
		_ = b.library.SortBy(b.settings.SortMode)
		b.showSounds()
	}
	if b.settings.GlobalHotkeys != prevGlobal || b.settings.InputBackend != prevBackend {
		b.restartInput()
	} else {
		b.pushSettingsToView()
	}
}

//export boardGoAction
func boardGoAction(handle C.uintptr_t, action C.int, id C.int64_t) {
	b := cgo.Handle(handle).Value().(*board)
	switch action {
	case C.BOARD_PLAY:
		if sound, ok := b.library.Find(int(id)); ok {
			b.play(sound)
		}
	case C.BOARD_STOP:
		b.stop()
		b.status("Detenido", nil)
	case C.BOARD_REMOVE:
		if b.active != nil && b.active.sound.ID == int(id) {
			b.stop()
		}
		if err := b.library.Remove(int(id)); err != nil {
			b.status("No se pudo eliminar", err)
			return
		}
		b.showSounds()
		b.syncBackendShortcuts()
		b.status("Sonido eliminado", nil)
	case C.BOARD_MOVE_LEFT:
		if err := b.library.Move(int(id), -1); err == nil {
			b.settings.SortMode = "manual"
			_ = b.library.SaveSettings(b.settings)
			b.showSounds()
			b.pushSettingsToView()
		}
	case C.BOARD_MOVE_RIGHT:
		if err := b.library.Move(int(id), 1); err == nil {
			b.settings.SortMode = "manual"
			_ = b.library.SaveSettings(b.settings)
			b.showSounds()
			b.pushSettingsToView()
		}
	case C.BOARD_OPEN_ASSETS:
		_ = exec.Command("xdg-open", b.library.SoundsDir()).Start()
	}
}

//export boardGoKey
func boardGoKey(handle C.uintptr_t, key *C.char) C.int {
	b := cgo.Handle(handle).Value().(*board)
	if b.capturing {
		return 0
	}
	k := C.GoString(key)
	if formatted := library.FormatKey(k); formatted != "" {
		cLbl := C.CString(formatted + " (ventana)")
		C.board_set_last_key(b.view, cLbl)
		C.free(unsafe.Pointer(cLbl))
	}
	if sound, ok := b.library.ByKey(k); ok {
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
	for {
		select {
		case msg := <-b.backendErrs:
			b.inputMu.Lock()
			b.inputStatus = msg
			b.inputMu.Unlock()
			b.pushSettingsToView()
		case ev := <-b.keyEvents:
			if formatted := library.FormatKey(ev.Shortcut); formatted != "" {
				cLbl := C.CString(formatted + " (" + ev.Backend + ")")
				C.board_set_last_key(b.view, cLbl)
				C.free(unsafe.Pointer(cLbl))
			}
			if !b.capturing {
				if sound, ok := b.library.ByKey(ev.Shortcut); ok {
					b.play(sound)
				}
			}
		default:
			goto checkPlayback
		}
	}

checkPlayback:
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
