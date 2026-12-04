package desktop

import (
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/boardview"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

const (
	idMixerClips = 5011
	idMixerReset = 5013

	tbmGetPos   = 0x0400
	tbmSetPos   = tbmGetPos + 5
	tbmSetRange = tbmGetPos + 6
	tbmPageSize = tbmGetPos + 21

	lbAddString    = 0x0180
	lbResetContent = 0x0184
	lbSetCurSel    = 0x0186
	lbGetCurSel    = 0x0188
	lbnSelChange   = 1

	tbThumbPosition = 4
	tbEndTrack      = 8
)

var initCommonControlsEx = syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx")

type mixerWidgets struct {
	master      uintptr
	masterValue uintptr
	list        uintptr
	clip        uintptr
	clipValue   uintptr
	feedback    uintptr
	sounds      []library.Sound
}

func initializeVolumeControls() bool {
	const barClasses = 0x00000004
	args := [2]uint32{8, barClasses}
	ok, _, _ := initCommonControlsEx.Call(uintptr(unsafe.Pointer(&args)))
	return ok != 0
}

func (b *board) volumeTrackbar(panel uintptr, level, x, y, width int) uintptr {
	trackbar := b.mkCtrl("msctls_trackbar32", "", wsTabStop|0x0010, 0, panel, 0) // TBS_NOTICKS
	pSendMessageW.Call(trackbar, tbmSetRange, 1, library.MaxVolume<<16)
	pSendMessageW.Call(trackbar, tbmPageSize, 0, 10)
	setTrackbarLevel(trackbar, level)
	moveControl(trackbar, x, y, width, 30)
	return trackbar
}

func trackbarLevel(hwnd uintptr) int {
	level, _, _ := pSendMessageW.Call(hwnd, tbmGetPos, 0, 0)
	return int(level)
}

func setTrackbarLevel(hwnd uintptr, level int) {
	pSendMessageW.Call(hwnd, tbmSetPos, 1, uintptr(level))
}

func (b *board) openVolume() {
	if b.volumeDlg != 0 || b.editDlg != 0 {
		return
	}
	if !initializeVolumeControls() {
		b.setStatus(i18n.Msg("volume_init_failed"), nil)
		return
	}
	hwnd := b.panel(b.t("volume"), 550, 515)
	if hwnd == 0 {
		b.setStatus(i18n.Msg("volume_open_failed"), nil)
		return
	}
	b.volumeDlg = hwnd
	mixer := &b.mixer
	title := b.mkCtrl("STATIC", b.t("master_volume"), ssLeft, 0, hwnd, b.fontBold)
	moveControl(title, 20, 20, 250, 25)
	mixer.master = b.volumeTrackbar(hwnd, b.library.MasterVolume(), 20, 47, 406)
	mixer.masterValue = b.mkCtrl("STATIC", "", ssLeft, 0, hwnd, b.fontNorm)
	moveControl(mixer.masterValue, 444, 49, 64, 25)
	title = b.mkCtrl("STATIC", b.t("volume_per_sound"), ssLeft, 0, hwnd, b.fontBold)
	moveControl(title, 20, 86, 250, 25)
	const listStyle = wsTabStop | wsVScroll | 0x0100 | 0x00800000 | 0x0001 // LBS_NOINTEGRALHEIGHT, WS_BORDER, LBS_NOTIFY
	mixer.list = b.mkCtrl("LISTBOX", "", listStyle, idMixerClips, hwnd, b.fontNorm)
	moveControl(mixer.list, 20, 113, 485, 155)
	title = b.mkCtrl("STATIC", b.t("selected_clip_volume"), ssLeft, 0, hwnd, b.fontBold)
	moveControl(title, 20, 283, 460, 23)
	mixer.clip = b.volumeTrackbar(hwnd, 0, 20, 306, 406)
	if mixer.clip == 0 || mixer.master == 0 {
		pDestroyWindow.Call(hwnd)
		b.setStatus(i18n.Msg("mixer_create_failed"), nil)
		return
	}
	mixer.clipValue = b.mkCtrl("STATIC", "", ssLeft|ssEndEllip, 0, hwnd, b.fontNorm)
	moveControl(mixer.clipValue, 20, 341, 480, 25)
	mixer.feedback = b.mkCtrl("STATIC", "", ssLeft, 0, hwnd, b.fontSm)
	moveControl(mixer.feedback, 20, 372, 480, 31)
	reset := b.mkCtrl("BUTTON", b.t("reset_volumes"), bsOwnerDraw|wsTabStop, idMixerReset, hwnd, b.fontNorm)
	closeButton := b.mkCtrl("BUTTON", b.t("close"), bsOwnerDraw|wsTabStop, idPanelCancel, hwnd, b.fontNorm)
	moveControl(reset, 20, 410, 203, 34)
	moveControl(closeButton, 412, 410, 93, 34)
	b.refreshMixer(0)
	b.showPanel(hwnd, mixer.master)
}

func (b *board) mixerSelectedClip() (library.Sound, bool) {
	index, _, _ := pSendMessageW.Call(b.mixer.list, lbGetCurSel, 0, 0)
	if index >= uintptr(len(b.mixer.sounds)) {
		return library.Sound{}, false
	}
	return b.mixer.sounds[index], true
}

func (b *board) refreshMixer(selectedID int) {
	mixer := &b.mixer
	mixer.sounds = b.library.Sounds()
	master := b.library.MasterVolume()
	setTrackbarLevel(mixer.master, master)
	pSendMessageW.Call(mixer.list, lbResetContent, 0, 0)
	if len(mixer.sounds) == 0 {
		addVolumeLine(mixer.list, b.t("no_sounds"))
	} else {
		selected := 0
		for i, sound := range mixer.sounds {
			addVolumeLine(mixer.list, sound.Name+"   ·   "+boardview.VolumeLabel(sound.Volume)+"   ·   "+boardview.EffectiveVolumeLabel(b.settings.Language, master, sound.Volume))
			if sound.ID == selectedID {
				selected = i
			}
		}
		pSendMessageW.Call(mixer.list, lbSetCurSel, uintptr(selected), 0)
	}
	b.selectMixerClip()
}

func addVolumeLine(list uintptr, line string) {
	pSendMessageW.Call(list, lbAddString, 0, uintptr(unsafe.Pointer(u16(line))))
}

func (b *board) selectMixerClip() {
	clip, ok := b.mixerSelectedClip()
	pEnableWindow.Call(b.mixer.clip, winBool(ok))
	setTrackbarLevel(b.mixer.clip, clip.Volume)
	b.showMixerReading(ok)
}

func (b *board) showMixerReading(hasClip bool) {
	master := trackbarLevel(b.mixer.master)
	pSetWindowTextW.Call(b.mixer.masterValue, uintptr(unsafe.Pointer(u16(boardview.VolumeLabel(master)))))
	reading := ""
	if hasClip {
		clip := trackbarLevel(b.mixer.clip)
		reading = boardview.VolumeLabel(clip) + "  ·  " + boardview.EffectiveVolumeLabel(b.settings.Language, master, clip)
	}
	pSetWindowTextW.Call(b.mixer.clipValue, uintptr(unsafe.Pointer(u16(reading))))
}

func (b *board) mixerSliderChanged(hwnd, notification uintptr) {
	if hwnd != b.mixer.master && hwnd != b.mixer.clip {
		return
	}
	clip, hasClip := b.mixerSelectedClip()
	b.showMixerReading(hasClip)
	if notification != tbEndTrack && notification != tbThumbPosition {
		return
	}
	var err error
	level := trackbarLevel(hwnd)
	if hwnd == b.mixer.master {
		if level == b.library.MasterVolume() {
			return
		}
		err = b.library.SetMasterVolume(level)
	} else if hasClip && clip.Volume != level {
		err = b.library.SetClipVolume(clip.ID, level)
	} else {
		return
	}
	b.mixerFeedback(i18n.Msg("volume_save_failed"), err)
	b.refreshMixer(clip.ID)
}

func (b *board) mixerFeedback(message i18n.Message, err error) {
	text := ""
	if err != nil {
		text = (boardview.Status{Message: message, Err: err}).Text(b.settings.Language)
	}
	pSetWindowTextW.Call(b.mixer.feedback, uintptr(unsafe.Pointer(u16(text))))
}

func (b *board) mixerCommand(wParam uintptr) bool {
	switch wParam & 0xFFFF {
	case idMixerClips:
		if wParam>>16&0xFFFF == lbnSelChange {
			b.selectMixerClip()
		}
		return true
	case idMixerReset:
		clip, _ := b.mixerSelectedClip()
		err := b.library.ResetVolumes()
		b.mixerFeedback(i18n.Msg("volume_reset_failed"), err)
		if err == nil {
			b.refreshMixer(clip.ID)
		}
		return true
	}
	return false
}
