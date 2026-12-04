package desktop

import (
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/boardview"
	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

const (
	idPanelSave   = 5001
	idPanelCancel = 5002
)

func windowText(hwnd uintptr) string {
	size, _, _ := pSendMessageW.Call(hwnd, 0x000E, 0, 0) // WM_GETTEXTLENGTH
	if size == 0 {
		return ""
	}
	text := make([]uint16, size+1)
	pSendMessageW.Call(hwnd, 0x000D, uintptr(len(text)), uintptr(unsafe.Pointer(&text[0]))) // WM_GETTEXT
	return syscall.UTF16ToString(text)
}

func (b *board) setMinimumSize(lParam uintptr) {
	if lParam == 0 {
		return
	}
	var info [10]int32 // MINMAXINFO
	size := unsafe.Sizeof(info)
	pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&info)), lParam, size)
	info[6], info[7] = 575, 350
	pRtlMoveMemory.Call(lParam, uintptr(unsafe.Pointer(&info)), size)
}

func moveControl(hwnd uintptr, x, y, width, height int) {
	pMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 1)
}

func (b *board) panel(title string, width, height int) uintptr {
	hwnd, _, _ := pCreateWindowExW.Call(
		wsExControlParent, uintptr(unsafe.Pointer(u16("PulsePanelWnd"))),
		uintptr(unsafe.Pointer(u16(title))), 0x80C80000,
		200, 160, uintptr(width), uintptr(height), b.hwnd, 0, b.hInst, 0,
	)
	if hwnd != 0 {
		setDarkTitleBar(hwnd)
	}
	return hwnd
}

func (b *board) showPanel(hwnd, focus uintptr) {
	pEnableWindow.Call(b.hwnd, 0)
	if b.setDlg != 0 {
		pEnableWindow.Call(b.setDlg, 0)
	}
	pShowWindow.Call(hwnd, swShow)
	pSetFocus.Call(focus)
}

func (b *board) restorePanelOwner() {
	if b.closing {
		return
	}
	pEnableWindow.Call(b.hwnd, 1)
	if b.setDlg != 0 {
		pEnableWindow.Call(b.setDlg, 1)
	}
	for _, slot := range b.slots {
		if slot.sound.ID == b.editID {
			pSetFocus.Call(slot.play)
			return
		}
	}
	pSetFocus.Call(b.btnVolume)
}

func (b *board) openEdit(sound library.Sound) {
	if b.editDlg != 0 || b.volumeDlg != 0 {
		return
	}
	if !initializeVolumeControls() {
		b.setStatus(i18n.Msg("volume_init_failed"), nil)
		return
	}
	hwnd := b.panel(b.t("edit_sound"), 550, 546)
	if hwnd == 0 {
		b.setStatus(i18n.Msg("editor_open_failed"), nil)
		return
	}
	b.editDlg, b.editID, b.capturing = hwnd, sound.ID, true
	nameLabel := b.mkCtrl("STATIC", b.t("sound_name"), ssLeft, 0, hwnd, b.fontBold)
	moveControl(nameLabel, 20, 20, 410, 22)
	b.editName = b.mkCtrl("EDIT", sound.Name, wsTabStop|esAutoHScroll|0x00800000, 0, hwnd, b.fontNorm)
	moveControl(b.editName, 20, 49, 425, 30)
	details := b.mkCtrl("STATIC", boardview.EditorDetails(sound), ssLeft, 0, hwnd, b.fontSm)
	moveControl(details, 20, 88, 425, 23)
	b.buildRegion(hwnd, sound)
	volumeTitle := b.mkCtrl("STATIC", b.t("clip_volume"), ssLeft, 0, hwnd, b.fontBold)
	moveControl(volumeTitle, 20, 312, 260, 22)
	b.editVolume = b.volumeTrackbar(hwnd, sound.Volume, 20, 335, 428)
	if b.editVolume == 0 {
		pDestroyWindow.Call(hwnd)
		b.setStatus(i18n.Msg("volume_create_failed"), nil)
		return
	}
	b.editEffective = b.mkCtrl("STATIC", "", ssLeft, 0, hwnd, b.fontNorm)
	moveControl(b.editEffective, 20, 370, 480, 22)
	b.showEditVolume()
	b.editError = b.mkCtrl("STATIC", "", ssLeft, 0, hwnd, b.fontSm)
	moveControl(b.editError, 20, 401, 480, 38)
	cancel := b.mkCtrl("BUTTON", b.t("cancel"), bsOwnerDraw|wsTabStop, idPanelCancel, hwnd, b.fontNorm)
	save := b.mkCtrl("BUTTON", b.t("save_changes"), bsOwnerDraw|wsTabStop, idPanelSave, hwnd, b.fontBold)
	moveControl(cancel, 260, 450, 91, 34)
	moveControl(save, 365, 450, 136, 34)
	b.playback.OpenEditor(sound)
	b.syncEditor()
	b.showPanel(hwnd, b.editName)
	pSendMessageW.Call(b.editName, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL
}

func (b *board) panelWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if hwnd == b.updateUI.window {
		if b.updateMessage(message, wParam) {
			return 0
		}
	}
	switch message {
	case wmCtlColorSt, wmCtlColorEdit, wmCtlColorListBox:
		pSetBkMode.Call(wParam, 1)
		color := rgb(0xF3, 0xF3, 0xF6)
		if lParam == b.editError || lParam == b.mixer.feedback {
			color = rgb(0xFF, 0xAC, 0xAC)
		}
		pSetTextColor.Call(wParam, color)
		if message == wmCtlColorEdit || message == wmCtlColorListBox {
			pSetBkColor.Call(wParam, rgb(0x14, 0x13, 0x1A))
			return b.brCard
		}
		return b.brBg
	case 0x002B: // WM_DRAWITEM
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmHScroll:
		if hwnd == b.editDlg && lParam == b.editVolume {
			b.showEditVolume()
		} else if hwnd == b.volumeDlg {
			b.mixerSliderChanged(lParam, wParam&0xFFFF)
		}
		return 0
	case wmCommand:
		if hwnd == b.volumeDlg && b.mixerCommand(wParam) {
			return 0
		}
		if hwnd == b.editDlg {
			switch wParam & 0xFFFF {
			case idRegionPreview:
				b.previewRegion()
				return 0
			case idRegionStart, idRegionStart + 1, idRegionStart + 2, idRegionStart + 3:
				if wParam>>16&0xffff == 0x0300 {
					b.showRegion()
				}
				return 0
			}
		}
		switch wParam & 0xFFFF {
		case idPanelCancel, 2: // IDCANCEL from the keyboard
			pDestroyWindow.Call(hwnd)
		case idPanelSave, 1: // IDOK from the keyboard
			if hwnd == b.editDlg {
				b.saveEdit(hwnd)
			} else if hwnd == b.volumeDlg {
				pDestroyWindow.Call(hwnd)
			}
		}
		return 0
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		if hwnd == b.editDlg {
			b.playback.CloseEditor()
			b.syncTransport()
			b.region = regionControls{}
			b.editDlg, b.editName, b.editError = 0, 0, 0
			b.editVolume, b.editEffective = 0, 0
			b.capturing = false
			b.restorePanelOwner()
			b.editID = 0
		} else if hwnd == b.volumeDlg {
			b.volumeDlg = 0
			b.mixer = mixerWidgets{}
			b.restorePanelOwner()
		}
		return 0
	}
	result, _, _ := pDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (b *board) showEditVolume() {
	level := trackbarLevel(b.editVolume)
	message := boardview.VolumeLabel(level) + "  ·  " +
		boardview.EffectiveVolumeLabel(b.settings.Language, b.library.MasterVolume(), level)
	pSetWindowTextW.Call(b.editEffective, uintptr(unsafe.Pointer(u16(message))))
}

func (b *board) saveEdit(hwnd uintptr) {
	region, err := b.readRegion()
	if err != nil {
		b.regionError(err)
		return
	}
	sound, err := b.playback.SaveEditor(windowText(b.editName), trackbarLevel(b.editVolume), region)
	if err != nil {
		status := boardview.Status{Message: i18n.Msg("save_failed"), Err: err}
		setWindowLabel(b.editError, status.Text(b.settings.Language))
		return
	}
	b.rebuildSlots()
	b.setStatus(i18n.Msg("saved_sound", sound.Name), nil)
	pDestroyWindow.Call(hwnd)
}
