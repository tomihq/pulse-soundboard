package desktop

import (
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/boardview"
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
	hwnd := b.panel("Editar sonido", 488, 260)
	if hwnd == 0 {
		b.setStatus("No se pudo abrir el editor")
		return
	}
	b.editDlg, b.editID, b.capturing = hwnd, sound.ID, true
	nameLabel := b.mkCtrl("STATIC", "Nombre del sonido", ssLeft, 0, hwnd, b.fontBold)
	moveControl(nameLabel, 20, 20, 410, 22)
	b.editName = b.mkCtrl("EDIT", sound.Name, wsTabStop|esAutoHScroll|0x00800000, 0, hwnd, b.fontNorm)
	moveControl(b.editName, 20, 49, 425, 30)
	details := b.mkCtrl("STATIC", boardview.EditorDetails(sound), ssLeft, 0, hwnd, b.fontSm)
	moveControl(details, 20, 88, 425, 23)
	b.editError = b.mkCtrl("STATIC", "", ssLeft, 0, hwnd, b.fontSm)
	moveControl(b.editError, 20, 118, 425, 38)
	cancel := b.mkCtrl("BUTTON", "Cancelar", bsOwnerDraw|wsTabStop, idPanelCancel, hwnd, b.fontNorm)
	save := b.mkCtrl("BUTTON", "Guardar cambios", bsOwnerDraw|wsTabStop, idPanelSave, hwnd, b.fontBold)
	moveControl(cancel, 207, 164, 91, 34)
	moveControl(save, 309, 164, 136, 34)
	b.showPanel(hwnd, b.editName)
	pSendMessageW.Call(b.editName, 0x00B1, 0, ^uintptr(0)) // EM_SETSEL
}

func (b *board) openVolume() {
	if b.volumeDlg != 0 || b.editDlg != 0 {
		return
	}
	hwnd := b.panel("Volumen", 490, 405)
	if hwnd == 0 {
		b.setStatus("No se pudo abrir el panel de volumen")
		return
	}
	b.volumeDlg = hwnd
	title := b.mkCtrl("STATIC", "Volumen por sonido", ssLeft, 0, hwnd, b.fontBold)
	moveControl(title, 20, 20, 425, 25)
	const listStyle = wsTabStop | wsVScroll | 0x0100 | 0x00800000 // LBS_NOINTEGRALHEIGHT, WS_BORDER
	list := b.mkCtrl("LISTBOX", "", listStyle, 0, hwnd, b.fontNorm)
	moveControl(list, 20, 52, 425, 243)
	sounds := b.library.Sounds()
	if len(sounds) == 0 {
		addVolumeLine(list, "Todavía no hay sonidos.")
	}
	for _, sound := range sounds {
		addVolumeLine(list, sound.Name+"    ·    "+boardview.VolumeLabel(sound))
	}
	closeButton := b.mkCtrl("BUTTON", "Cerrar", bsOwnerDraw|wsTabStop, idPanelCancel, hwnd, b.fontNorm)
	moveControl(closeButton, 352, 310, 93, 34)
	b.showPanel(hwnd, closeButton)
}

func addVolumeLine(list uintptr, line string) {
	pSendMessageW.Call(list, 0x0180, 0, uintptr(unsafe.Pointer(u16(line)))) // LB_ADDSTRING
}

func (b *board) panelWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	switch message {
	case wmCtlColorSt, wmCtlColorEdit, wmCtlColorListBox:
		pSetBkMode.Call(wParam, 1)
		color := rgb(0xF3, 0xF3, 0xF6)
		if lParam == b.editError {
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
	case wmCommand:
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
			b.editDlg, b.editName, b.editError = 0, 0, 0
			b.capturing = false
			b.restorePanelOwner()
			b.editID = 0
		} else if hwnd == b.volumeDlg {
			b.volumeDlg = 0
			b.restorePanelOwner()
		}
		return 0
	}
	result, _, _ := pDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return result
}

func (b *board) saveEdit(hwnd uintptr) {
	sound, err := b.library.Rename(b.editID, windowText(b.editName))
	if err != nil {
		pSetWindowTextW.Call(b.editError, uintptr(unsafe.Pointer(u16(boardview.Message("No se pudo guardar", err)))))
		return
	}
	b.rebuildSlots()
	b.setStatus("Cambios guardados: " + sound.Name)
	pDestroyWindow.Call(hwnd)
}
