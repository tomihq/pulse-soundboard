//go:build linux && cgo

package desktop

/*
#cgo pkg-config: gtk+-3.0
#include <stdlib.h>
#include <gtk/gtk.h>
#include "view.h"
*/
import "C"

import (
	"context"
	_ "embed"
	"fmt"
	"os/exec"
	"runtime"
	"runtime/cgo"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	appboard "github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/boardview"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/input"
	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/platform/linux"
	"github.com/tomihq/live-engine-soundboard/internal/playback"
	"github.com/tomihq/live-engine-soundboard/internal/update"
	"github.com/tomihq/live-engine-soundboard/internal/version"
)

//go:embed style.css
var style string

//go:embed icon.png
var iconPNG []byte

type board struct {
	ctx        context.Context
	view       *C.BoardView
	library    *library.Library
	playback   *appboard.Playback
	workers    sync.WaitGroup
	capturing  bool
	settings   input.Settings
	lastStatus boardview.Status
	lastKey    i18n.Message
	updater    *update.Desktop

	inputMu      sync.Mutex
	inputCancel  context.CancelFunc
	inputBackend input.Backend
	inputStatus  boardview.Status
	keyEvents    chan input.KeyEvent
	backendErrs  chan boardview.Status
}

// Run owns GTK on its calling thread until the window is closed.
func Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	css := C.CString(style)
	appName := C.CString(i18n.English.Text("app_name"))
	ready := C.board_init(css, appName)
	C.free(unsafe.Pointer(appName))
	C.free(unsafe.Pointer(css))
	if ready == 0 {
		return i18n.Msg("gtk_unavailable")
	}

	lib, lock, err := linux.OpenLibrary()
	if err != nil {
		return startError(i18n.English, err)
	}
	defer lock.Close()
	target := update.InstalledTarget()
	store, _ := update.Open(lib.Dir())
	if store != nil {
		path, pendingErr := store.BootPackage(target, version.Version)
		if pendingErr == nil && path != "" {
			if pendingErr = target.Install(path); pendingErr == nil {
				_ = store.Clear()
				_ = lock.Close()
				return target.Restart()
			}
		}
		if pendingErr != nil {
			_ = store.RecordInstallFailure()
		}
	}
	settings := input.LoadSettings(lib.Dir())

	player, err := linux.NewPlayer(playback.Clip{})
	if err != nil {
		return startError(settings.Language, err)
	}

	b := &board{
		ctx:         ctx,
		library:     lib,
		settings:    settings,
		keyEvents:   make(chan input.KeyEvent, 32),
		backendErrs: make(chan boardview.Status, 8),
	}
	handle := cgo.NewHandle(b)
	defer handle.Delete()
	b.view = C.board_new(C.uintptr_t(handle))
	if b.view == nil {
		return startError(b.settings.Language, i18n.Msg("wake_init_failed"))
	}
	defer C.board_free(b.view)
	b.playback = appboard.NewPlayback(ctx, lib, player.StartFile, func() {
		C.board_notify(b.view)
	}, player.StartPrepared)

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
	b.status(i18n.Msg("ready"), nil)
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
	b.updater = update.NewDesktop(ctx, store, target, version.Version, func() { C.board_notify(b.view) })
	C.board_run(b.view)
	b.stopInput()
	b.playback.Shutdown()
	b.workers.Wait()
	install, restart := b.updater.Stop()
	if install && ctx.Err() == nil && store != nil {
		path, _, err := store.Pending()
		if err == nil && path != "" {
			err = target.Install(path)
			if err == nil {
				_ = store.Clear()
				if restart {
					_ = lock.Close()
					return target.Restart()
				}
			}
		}
		if err != nil {
			_ = store.RecordInstallFailure()
			if restart {
				_ = lock.Close()
				return target.Restart()
			}
		}
	}
	return nil
}

func startError(lang i18n.Language, err error) error {
	appName := C.CString(lang.Text("app_name"))
	closeLabel := C.CString(lang.Text("close"))
	message := C.CString(lang.ErrorText(err))
	C.board_start_error(appName, closeLabel, message)
	C.free(unsafe.Pointer(appName))
	C.free(unsafe.Pointer(closeLabel))
	C.free(unsafe.Pointer(message))
	return err
}

func (b *board) showSounds() {
	C.board_clear_slots(b.view)
	sounds := b.library.Sounds()
	for index, sound := range sounds {
		b.addSlot(sound, index, len(sounds))
	}
	var hasSlots C.int
	if len(sounds) > 0 {
		hasSlots = 1
	}
	C.board_show_slots(b.view, hasSlots)
	b.syncTransport()
}

func (b *board) addSlot(sound library.Sound, index, count int) {
	name := C.CString(sound.Name)
	shortcut := C.CString(library.FormatKey(sound.Key))
	menu := C.board_add_slot(b.view, C.int64_t(sound.ID), name, shortcut)
	C.free(unsafe.Pointer(name))
	C.free(unsafe.Pointer(shortcut))
	for _, item := range boardview.ClipMenu(b.settings.Language, index, count) {
		label := C.CString(item.Label)
		var enabled C.int
		if item.Enabled {
			enabled = 1
		}
		C.board_add_clip_action(b.view, menu, C.int64_t(sound.ID), C.int(item.Action), label, enabled)
		C.free(unsafe.Pointer(label))
	}
}

func (b *board) syncTransport() {
	state := b.playback.State()
	controls := boardview.Transport(b.settings.Language, state)
	var canPause, canStop C.int
	if controls.PauseEnabled {
		canPause = 1
	}
	if controls.StopEnabled {
		canStop = 1
	}
	active := make([]C.int64_t, 0)
	for _, sound := range b.library.Sounds() {
		state := b.playback.SoundState(sound.ID)
		if state.HasPlayback {
			id := C.int64_t(sound.ID)
			if state.Paused {
				id = -id
			}
			active = append(active, id)
		}
	}
	label := C.CString(controls.PauseLabel)
	playing := C.CString(boardview.PlaybackBadge(b.settings.Language, false))
	paused := C.CString(boardview.PlaybackBadge(b.settings.Language, true))
	C.board_transport(b.view, unsafe.SliceData(active), C.size_t(len(active)), canPause, canStop, label, playing, paused)
	C.free(unsafe.Pointer(label))
	C.free(unsafe.Pointer(playing))
	C.free(unsafe.Pointer(paused))
	b.pollUpdate()
}

func (b *board) status(message i18n.Message, err error) {
	b.lastStatus = boardview.Status{Message: message, Err: err}
	b.showStatus()
	b.syncTransport()
}

func (b *board) showStatus() {
	var isError C.int
	if b.lastStatus.Err != nil {
		isError = 1
	}
	text := C.CString(b.lastStatus.Text(b.settings.Language))
	C.board_status(b.view, text, isError)
	C.free(unsafe.Pointer(text))
}

func (b *board) pushSettingsToView() {
	b.inputMu.Lock()
	st := b.inputStatus.Text(b.settings.Language)
	b.inputMu.Unlock()

	var enabled C.int
	if b.settings.GlobalHotkeys {
		enabled = 1
	}
	cBackend := C.CString(b.settings.InputBackend)
	cSort := C.CString(string(b.library.SortMode()))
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
		b.inputStatus = boardview.Status{Message: i18n.Msg("backend_disabled")}
		b.inputMu.Unlock()
		b.pushSettingsToView()
		return
	}

	be := input.NewBackend(b.settings.InputBackend)
	inCtx, cancel := context.WithCancel(b.ctx)
	b.inputMu.Lock()
	b.inputCancel = cancel
	b.inputBackend = be
	b.inputStatus = boardview.Status{Message: i18n.Msg("backend_active", be.Name())}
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
			case b.backendErrs <- boardview.Status{Message: i18n.Msg("backend_error", be.Name()), Err: err}:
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
				Description: b.settings.Language.Text("play_sound", s.Name),
			})
		}
	}
	go func() {
		_ = be.SyncShortcuts(bindings)
	}()
}

func (b *board) importAudio(paths []string) bool {
	result := b.library.Import(paths)
	if len(result.Sounds) > 0 {
		b.showSounds()
		b.syncBackendShortcuts()
		C.board_scroll_to_last(b.view)
	}
	b.status(boardview.ImportMessage(result), result.Err)
	return len(result.Sounds) > 0
}

func (b *board) playStatus(sound library.Sound, err error) {
	b.status(boardview.PlayMessage(sound, err), err)
}

func (b *board) playShortcut(key string) bool {
	sound, found, err := b.playback.PlayShortcut(key)
	if found {
		b.playStatus(sound, err)
	}
	return found
}

//export boardGoPopulateAudioFilter
func boardGoPopulateAudioFilter(handle C.uintptr_t, filter *C.GtkFileFilter) {
	for _, ext := range library.AudioExtensions() {
		// GTK file glob patterns are case-sensitive.
		var pattern strings.Builder
		pattern.WriteString("*.")
		for _, letter := range ext[1:] {
			if letter >= 'a' && letter <= 'z' {
				fmt.Fprintf(&pattern, "[%c%c]", letter-'a'+'A', letter)
			} else {
				pattern.WriteRune(letter)
			}
		}
		cPattern := C.CString(pattern.String())
		C.gtk_file_filter_add_pattern(filter, cPattern)
		C.free(unsafe.Pointer(cPattern))
	}
	b := cgo.Handle(handle).Value().(*board)
	name := C.CString(boardview.AudioFilterLabel(b.settings.Language))
	C.gtk_file_filter_set_name(filter, name)
	C.free(unsafe.Pointer(name))
}

//export boardGoImport
func boardGoImport(handle C.uintptr_t, paths **C.char, count C.size_t) C.int {
	b := cgo.Handle(handle).Value().(*board)
	selected := make([]string, int(count))
	for i, file := range unsafe.Slice(paths, int(count)) {
		selected[i] = C.GoString(file)
	}
	if b.importAudio(selected) {
		return 1
	}
	return 0
}

//export boardGoBind
func boardGoBind(handle C.uintptr_t, id C.int64_t, key *C.char) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	sound, err := b.library.AssignShortcut(int(id), C.GoString(key))
	if err != nil {
		return C.CString(boardview.ShortcutError(b.settings.Language, err))
	}
	b.syncBackendShortcuts()
	b.showSounds()
	b.status(boardview.ShortcutMessage(sound), nil)
	return nil
}

//export boardGoSetCapturing
func boardGoSetCapturing(handle C.uintptr_t, capturing C.int) {
	b := cgo.Handle(handle).Value().(*board)
	b.capturing = capturing != 0
}

//export boardGoPopulateSettings
func boardGoPopulateSettings(handle C.uintptr_t, sortCombo, inputCombo *C.GtkComboBoxText) {
	b := cgo.Handle(handle).Value().(*board)
	lang := b.settings.Language
	for _, option := range boardview.SortOptions(lang) {
		addOption(sortCombo, string(option.Mode), option.Label)
	}
	for _, option := range input.AvailableBackends() {
		addOption(inputCombo, option.ID, lang.Text(option.LabelKey))
	}
}

func addOption(combo *C.GtkComboBoxText, id, label string) {
	cID, cLabel := C.CString(id), C.CString(label)
	C.gtk_combo_box_text_append(combo, cID, cLabel)
	C.free(unsafe.Pointer(cID))
	C.free(unsafe.Pointer(cLabel))
}

//export boardGoSaveInputSettings
func boardGoSaveInputSettings(handle C.uintptr_t, globalEnabled C.int, backendMode *C.char) {
	b := cgo.Handle(handle).Value().(*board)
	next := b.settings
	next.GlobalHotkeys = globalEnabled != 0
	next.InputBackend = C.GoString(backendMode)
	if next == b.settings {
		return
	}
	if err := next.Save(b.library.Dir()); err != nil {
		b.status(i18n.Msg("settings_save_failed"), err)
		return
	}
	b.settings = next
	b.restartInput()
}

//export boardGoSortSounds
func boardGoSortSounds(handle C.uintptr_t, sort *C.char) {
	b := cgo.Handle(handle).Value().(*board)
	if err := b.library.SortBy(library.SortMode(C.GoString(sort))); err != nil {
		b.status(i18n.Msg("sort_failed"), err)
	} else {
		b.showSounds()
	}
	b.pushSettingsToView()
}

//export boardGoAction
func boardGoAction(handle C.uintptr_t, action C.int, id C.int64_t) {
	b := cgo.Handle(handle).Value().(*board)
	switch action {
	case C.BOARD_PLAY:
		b.playStatus(b.playback.PlayID(int(id)))
	case C.BOARD_STOP:
		b.playback.Stop()
		b.syncEditor()
		b.status(i18n.Msg("stopped"), nil)
	case C.BOARD_PAUSE:
		err := b.playback.TogglePause()
		b.status(boardview.PauseMessage(b.playback.State(), err), err)
	case C.BOARD_OPEN_ASSETS:
		if err := exec.Command("xdg-open", b.library.SoundsDir()).Start(); err != nil {
			b.status(i18n.Msg("open_folder_failed"), err)
		}
	}
}

//export boardGoClipAction
func boardGoClipAction(handle C.uintptr_t, id C.int64_t, command C.int) {
	b := cgo.Handle(handle).Value().(*board)
	action := boardview.ClipAction(command)
	switch action {
	case boardview.EditClip, boardview.BindClip:
		sound, found := b.library.Find(int(id))
		if !found {
			return
		}
		if action == boardview.BindClip {
			var hasKey C.int
			if sound.Key != "" {
				hasKey = 1
			}
			C.board_open_bind(b.view, id, hasKey)
		} else {
			name := C.CString(sound.Name)
			info := C.CString(boardview.EditorDetails(sound))
			b.playback.OpenEditor(sound)
			C.board_open_edit(b.view, id, name, info, C.int(sound.Volume), C.int(b.library.MasterVolume()), C.int(library.MaxVolume),
				C.int(sound.Start), C.int(sound.End), C.int(sound.In), C.int(sound.Out), boolInt(sound.Loop))
			b.syncEditor()
			C.free(unsafe.Pointer(name))
			C.free(unsafe.Pointer(info))
		}
	case boardview.DuplicateClip:
		sound, err := b.library.Duplicate(int(id), b.settings.Language)
		if err == nil {
			b.showSounds()
			if b.library.SortMode() == library.SortManual {
				C.board_scroll_to_last(b.view)
			}
		}
		b.status(boardview.DuplicateMessage(sound, err), err)
	case boardview.MoveClipEarlier, boardview.MoveClipLater:
		if err := b.library.Move(int(id), action.Direction()); err != nil {
			b.status(i18n.Msg("move_failed"), err)
			return
		}
		b.showSounds()
		b.pushSettingsToView()
	case boardview.RemoveClip:
		err := b.playback.Remove(int(id))
		b.showSounds()
		b.syncBackendShortcuts()
		if err != nil {
			b.status(i18n.Msg("remove_failed"), err)
		} else {
			b.status(i18n.Msg("removed_sound"), nil)
		}
	}
}

func boolInt(value bool) C.int {
	if value {
		return 1
	}
	return 0
}

func (b *board) syncEditor() {
	e, ready := b.playback.EditorResult()
	if !ready {
		return
	}
	if e.Err != nil {
		msg := C.CString(b.settings.Language.ErrorText(e.Err))
		C.board_editor_audio(b.view, 0, nil, 0, msg)
		C.free(unsafe.Pointer(msg))
		return
	}
	C.board_editor_audio(b.view, C.int(e.Wave.Duration), (*C.float)(unsafe.Pointer(&e.Wave.Peaks[0])), C.int(len(e.Wave.Peaks)), nil)
	C.board_editor_preview(b.view, boolInt(b.playback.Previewing()))
}

//export boardGoRegion
func boardGoRegion(handle C.uintptr_t, action C.int, name *C.char, level C.int, start, end, in, out *C.char, loop C.int) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	if action == 2 {
		b.playback.CloseEditor()
		b.syncTransport()
		return nil
	}
	if action == 1 && b.playback.Previewing() {
		b.playback.StopPreview()
		b.syncEditor()
		b.syncTransport()
		return nil
	}
	region, err := boardview.ParseRegion(C.GoString(start), C.GoString(end), C.GoString(in), C.GoString(out), loop != 0)
	if err != nil {
		return C.CString(b.settings.Language.ErrorText(err))
	}
	if action == 1 {
		err = b.playback.Preview(region, int(level))
		b.syncEditor()
		b.syncTransport()
	} else {
		var sound library.Sound
		sound, err = b.playback.SaveEditor(C.GoString(name), int(level), region)
		if err == nil {
			b.showSounds()
			b.syncBackendShortcuts()
			b.status(i18n.Msg("saved_sound", sound.Name), nil)
		}
	}
	if err != nil {
		return C.CString(b.settings.Language.ErrorText(err))
	}
	return nil
}

//export boardGoRegionLabel
func boardGoRegionLabel(handle C.uintptr_t, start, end, in, out *C.char, duration C.int) *C.char {
	region, err := boardview.ParseRegion(C.GoString(start), C.GoString(end), C.GoString(in), C.GoString(out), false)
	b := cgo.Handle(handle).Value().(*board)
	if err != nil {
		return C.CString(b.settings.Language.ErrorText(err))
	}
	return C.CString(boardview.RegionLabel(b.settings.Language, region, int(duration)))
}

//export boardGoRegionDrag
func boardGoRegionDrag(start, end *C.char, handle, duration, point C.int) C.int {
	r, err := boardview.ParseRegion(C.GoString(start), C.GoString(end), "", "", false)
	if err != nil {
		r = library.Region{}
	}
	if handle < 0 {
		return C.int(boardview.RegionHandle(r, int(duration), int(point)))
	}
	return C.int(boardview.DragRegion(r, int(handle), int(duration), int(point)))
}

//export boardGoVolumeLimit
func boardGoVolumeLimit() C.int { return C.int(library.MaxVolume) }

//export boardGoMasterVolume
func boardGoMasterVolume(handle C.uintptr_t) C.int {
	b := cgo.Handle(handle).Value().(*board)
	return C.int(b.library.MasterVolume())
}

//export boardGoVolumeRows
func boardGoVolumeRows(handle C.uintptr_t, dialog *C.GtkWidget) {
	b := cgo.Handle(handle).Value().(*board)
	for _, sound := range b.library.Sounds() {
		name := C.CString(sound.Name)
		C.board_add_volume_row(dialog, C.int64_t(sound.ID), name, C.int(sound.Volume))
		C.free(unsafe.Pointer(name))
	}
}

//export boardGoEffectiveVolume
func boardGoEffectiveVolume(handle C.uintptr_t, master, clip C.int) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	return C.CString(boardview.EffectiveVolumeLabel(b.settings.Language, int(master), int(clip)))
}

//export boardGoSetVolume
func boardGoSetVolume(handle C.uintptr_t, id C.int64_t, level C.int) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	var err error
	if id == 0 {
		err = b.library.SetMasterVolume(int(level))
	} else {
		err = b.library.SetClipVolume(int(id), int(level))
	}
	if err != nil {
		return C.CString((boardview.Status{Message: i18n.Msg("volume_save_failed"), Err: err}).Text(b.settings.Language))
	}
	return nil
}

//export boardGoResetVolumes
func boardGoResetVolumes(handle C.uintptr_t) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	if err := b.library.ResetVolumes(); err != nil {
		return C.CString((boardview.Status{Message: i18n.Msg("volume_reset_failed"), Err: err}).Text(b.settings.Language))
	}
	return nil
}

//export boardGoKey
func boardGoKey(handle C.uintptr_t, key *C.char) C.int {
	b := cgo.Handle(handle).Value().(*board)
	if b.capturing {
		return 0
	}
	k := C.GoString(key)
	if formatted := library.FormatKey(k); formatted != "" {
		b.lastKey = i18n.Msg("window_key", formatted)
		b.showLastKey()
	}
	if b.playShortcut(k) {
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
				b.lastKey = i18n.Msg("global_key", formatted, ev.Backend)
				b.showLastKey()
			}
			// The Wayland portal can deliver a shortcut without a window key event.
			if !b.capturing && (ev.Backend == "portal" || C.board_has_focus(b.view) == 0) {
				b.playShortcut(ev.Shortcut)
			}
		default:
			goto checkPlayback
		}
	}

checkPlayback:
	for _, result := range b.playback.Finished() {
		if result.Preview && result.Err != nil {
			msg := C.CString(b.settings.Language.ErrorText(result.Err))
			C.board_editor_error(b.view, msg)
			C.free(unsafe.Pointer(msg))
		} else if !result.Preview {
			b.status(boardview.FinishMessage(result.Sound, result.Err), result.Err)
		}
	}
	b.syncEditor()
	b.syncTransport()
	b.pollUpdate()
}

func (b *board) showLastKey() {
	label := C.CString(b.lastKey.Text(b.settings.Language))
	C.board_set_last_key(b.view, label)
	C.free(unsafe.Pointer(label))
}

//export boardGoText
func boardGoText(handle C.uintptr_t, key *C.char) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	return C.CString(b.settings.Language.Text(C.GoString(key)))
}

//export boardGoPopulateLanguages
func boardGoPopulateLanguages(handle C.uintptr_t, combo *C.GtkComboBoxText) {
	b := cgo.Handle(handle).Value().(*board)
	for _, lang := range i18n.Languages() {
		addOption(combo, string(lang), lang.Name())
	}
	active := C.CString(string(b.settings.Language))
	C.gtk_combo_box_set_active_id((*C.GtkComboBox)(unsafe.Pointer(combo)), active)
	C.free(unsafe.Pointer(active))
}

//export boardGoSetLanguage
func boardGoSetLanguage(handle C.uintptr_t, id *C.char) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	lang := i18n.Language(C.GoString(id))
	if !lang.Valid() {
		return C.CString(string(b.settings.Language))
	}
	if lang == b.settings.Language {
		return nil
	}
	next := b.settings
	next.Language = lang
	if err := next.Save(b.library.Dir()); err != nil {
		b.status(i18n.Msg("settings_save_failed"), err)
		return C.CString(string(b.settings.Language))
	}
	b.settings = next
	C.board_retranslate(b.view)
	b.showSounds()
	b.showStatus()
	b.showLastKey()
	b.pushSettingsToView()
	b.syncUpdate()
	return nil
}

//export boardGoTextArg
func boardGoTextArg(handle C.uintptr_t, key, value *C.char) *C.char {
	b := cgo.Handle(handle).Value().(*board)
	return C.CString(b.settings.Language.Text(C.GoString(key), C.GoString(value)))
}
