//go:build windows

package desktop

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	appboard "github.com/tomihq/live-engine-soundboard/internal/board"
	"github.com/tomihq/live-engine-soundboard/internal/boardview"
	"github.com/tomihq/live-engine-soundboard/internal/input"
	"github.com/tomihq/live-engine-soundboard/internal/library"
	"github.com/tomihq/live-engine-soundboard/internal/platform/windows"
	"github.com/tomihq/live-engine-soundboard/internal/version"
)

const (
	idBtnImport   = 1001
	idBtnStop     = 1002
	idBtnSettings = 1003
	idLinkGitHub  = 1004
	idBtnPause    = 1005
	idBtnVolume   = 1006
	idSlotPlay    = 2000
	idSlotMenu    = 2001

	idCapCancel = 3001
	idCapClear  = 3002

	idSetGlobal = 4001
	idSetSort   = 4002
	idSetAssets = 4003
	idSetGitHub = 4004
	idSetClose  = 4005
	idSetTab    = 4010
)

type slotWidgets struct {
	sound  library.Sound
	play   uintptr
	key    uintptr
	state  uintptr
	menu   uintptr
	bounds rect
}

type board struct {
	ctx       context.Context
	hInst     uintptr
	hwnd      uintptr
	gridHwnd  uintptr
	btnImp    uintptr
	btnStop   uintptr
	btnPause  uintptr
	btnVolume uintptr
	btnSet    uintptr
	lblStat   uintptr
	lblVer    uintptr
	lnkGH     uintptr

	fontNorm uintptr
	fontBold uintptr
	fontSm   uintptr
	brBg     uintptr
	brCard   uintptr
	brCardPl uintptr
	brBorder uintptr
	brAccent uintptr
	brBtn    uintptr
	brPrim   uintptr

	library   *library.Library
	settings  input.Settings
	slots     []slotWidgets
	scrollY   int32
	playback  *appboard.Playback
	capturing bool

	mu          sync.Mutex
	inputCancel context.CancelFunc
	keyEvents   chan input.KeyEvent
	lastKey     string

	capDlg   uintptr
	capSound library.Sound
	capErr   uintptr

	setDlg        uintptr
	setGlobal     uintptr
	setSort       uintptr
	setDiagLbl    uintptr
	settingsTabs  [3]uintptr
	settingsPages [3][]uintptr
	settingsPage  int

	editDlg       uintptr
	editName      uintptr
	editError     uintptr
	editID        int
	region        regionControls
	editVolume    uintptr
	editEffective uintptr
	volumeDlg     uintptr
	mixer         mixerWidgets
	closing       bool
}

func Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	lib, lock, err := windows.OpenLibrary()
	if err != nil {
		pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(err.Error()))), uintptr(unsafe.Pointer(u16("Pulse Soundboard"))), mbOK|mbIconError)
		return err
	}
	defer lock.Close()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	b := &board{
		ctx:       ctx,
		hInst:     hInst,
		library:   lib,
		settings:  input.LoadSettings(lib.Dir()),
		keyEvents: make(chan input.KeyEvent, 32),
		fontNorm:  createUIFont(-15, false),
		fontBold:  createUIFont(-15, true),
		fontSm:    createUIFont(-13, false),
	}
	b.brBg, _, _ = pCreateSolidBrush.Call(rgb(0x0C, 0x0C, 0x0F))
	b.brCard, _, _ = pCreateSolidBrush.Call(rgb(0x14, 0x13, 0x1A))
	b.brCardPl, _, _ = pCreateSolidBrush.Call(rgb(0x21, 0x1D, 0x36))
	b.brBorder, _, _ = pCreateSolidBrush.Call(rgb(0x26, 0x24, 0x2F))
	b.brAccent, _, _ = pCreateSolidBrush.Call(rgb(0xA7, 0x8B, 0xFA))
	b.brBtn, _, _ = pCreateSolidBrush.Call(rgb(0x1B, 0x19, 0x24))
	b.brPrim, _, _ = pCreateSolidBrush.Call(rgb(0x6F, 0x5C, 0xCB))

	defer func() {
		for _, obj := range []uintptr{b.fontNorm, b.fontBold, b.fontSm, b.brBg, b.brCard, b.brCardPl, b.brBorder, b.brAccent, b.brBtn, b.brPrim} {
			if obj != 0 {
				pDeleteObject.Call(obj)
			}
		}
	}()

	cursor, _, _ := pLoadCursorW.Call(0, idcArrow)
	appIcon, _, _ := pLoadIconW.Call(hInst, 1)
	b.registerClasses(cursor, appIcon)

	hwnd, _, err := pCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(u16("LiveEngineMainWnd"))),
		uintptr(unsafe.Pointer(u16("Pulse Soundboard"))),
		wsOverlappedWindow|wsClipChildren,
		100, 100, 880, 540,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	b.hwnd = hwnd
	b.playback = appboard.NewPlayback(ctx, lib, windows.StartFile, func() {
		pPostMessageW.Call(hwnd, wmAppWake, 0, 0)
	}, windows.StartPrepared)
	pSetWindowLongPtrW.Call(hwnd, ^uintptr(20), uintptr(unsafe.Pointer(b)))
	setDarkTitleBar(hwnd)
	pDragAcceptFiles.Call(hwnd, 1)

	b.buildMainChildren()
	b.rebuildSlots()
	b.restartInput()

	pShowWindow.Call(hwnd, swShow)
	pUpdateWindow.Call(hwnd)

	go func() {
		<-ctx.Done()
		pPostMessageW.Call(hwnd, wmClose, 0, 0)
	}()

	var m winMsg
	for {
		ret, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		root, _, _ := pGetAncestor.Call(m.hwnd, 2) // GA_ROOT
		if root != 0 && root == b.hwnd && !b.capturing &&
			(m.message == wmKeyDown || m.message == wmSysKeyDown) &&
			m.wParam != 0x09 && m.wParam != 0x0D && m.wParam != 0x20 &&
			b.playShortcut(input.WindowShortcut(uint16(m.wParam))) {
			continue
		}
		if root != 0 && (root == b.hwnd || root == b.setDlg || root == b.editDlg || root == b.volumeDlg) {
			if handled, _, _ := pIsDialogMessageW.Call(root, uintptr(unsafe.Pointer(&m))); handled != 0 {
				continue
			}
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	b.stopInput()
	b.playback.Shutdown()
	return nil
}

func (b *board) registerClasses(cursor, appIcon uintptr) {
	mainProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.mainWndProc(hwnd, uMsg, wParam, lParam)
	})
	gridProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.gridWndProc(hwnd, uMsg, wParam, lParam)
	})
	capProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.capWndProc(hwnd, uMsg, wParam, lParam)
	})
	setProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.setWndProc(hwnd, uMsg, wParam, lParam)
	})

	panelProc := syscall.NewCallback(b.panelWndProc)
	waveProc := syscall.NewCallback(b.waveWndProc)

	classes := []struct {
		name string
		proc uintptr
		bg   uintptr
	}{
		{"LiveEngineMainWnd", mainProc, b.brBg},
		{"LiveEngineGridWnd", gridProc, b.brBg},
		{"LiveEngineCapWnd", capProc, b.brBg},
		{"LiveEngineSetWnd", setProc, b.brBg},
		{"PulsePanelWnd", panelProc, b.brBg},
		{"PulseWaveWnd", waveProc, b.brBg},
	}
	for _, c := range classes {
		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   c.proc,
			hInstance:     b.hInst,
			hIcon:         appIcon,
			hCursor:       cursor,
			hbrBackground: c.bg,
			lpszClassName: u16(c.name),
			hIconSm:       appIcon,
		}
		pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	}
}

func (b *board) mkCtrl(cls, text string, style, id uintptr, parent uintptr, font uintptr) uintptr {
	h, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(u16(cls))), uintptr(unsafe.Pointer(u16(text))),
		wsChild|wsVisible|style, 0, 0, 10, 10, parent, id, b.hInst, 0,
	)
	if font != 0 {
		pSendMessageW.Call(h, wmSetFont, font, 1)
	}
	return h
}

func (b *board) buildMainChildren() {
	b.btnImp = b.mkCtrl("BUTTON", "Importar audio...", bsOwnerDraw|wsTabStop, idBtnImport, b.hwnd, b.fontBold)
	b.btnStop = b.mkCtrl("BUTTON", "Detener todo", bsOwnerDraw|wsTabStop|wsDisabled, idBtnStop, b.hwnd, b.fontNorm)
	b.btnPause = b.mkCtrl("BUTTON", "Pausar", bsOwnerDraw|wsTabStop|wsDisabled, idBtnPause, b.hwnd, b.fontNorm)
	b.btnVolume = b.mkCtrl("BUTTON", "Volumen", bsOwnerDraw|wsTabStop, idBtnVolume, b.hwnd, b.fontNorm)
	b.btnSet = b.mkCtrl("BUTTON", "⚙ Ajustes", bsOwnerDraw|wsTabStop, idBtnSettings, b.hwnd, b.fontNorm)

	b.gridHwnd, _, _ = pCreateWindowExW.Call(wsExControlParent, uintptr(unsafe.Pointer(u16("LiveEngineGridWnd"))),
		0, wsChild|wsVisible|wsVScroll|wsClipChildren, 0, 0, 10, 10, b.hwnd, 0, b.hInst, 0)

	b.lblStat = b.mkCtrl("STATIC", "Listo — Arrastrá audios WAV, MP3 u OGG acá", ssLeft|ssEndEllip, 0, b.hwnd, b.fontSm)
	b.lblVer = b.mkCtrl("STATIC", "v"+version.Version, ssLeft, 0, b.hwnd, b.fontSm)
	b.lnkGH = b.mkCtrl("STATIC", "GitHub", ssLeft|ssNotify, idLinkGitHub, b.hwnd, b.fontSm)
	b.layoutMain()
}

func (b *board) layoutMain() {
	var rc rect
	pGetClientRect.Call(b.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := rc.right - rc.left
	h := rc.bottom - rc.top
	if w < 200 || h < 150 {
		return
	}
	pMoveWindow.Call(b.btnImp, 18, 14, 138, 36, 1)
	pMoveWindow.Call(b.btnStop, 164, 14, 99, 36, 1)
	pMoveWindow.Call(b.btnPause, 271, 14, 83, 36, 1)
	pMoveWindow.Call(b.btnVolume, uintptr(w-181), 14, 75, 36, 1)
	pMoveWindow.Call(b.btnSet, uintptr(w-99), 14, 81, 36, 1)

	gridH := h - 62 - 34
	if gridH < 60 {
		gridH = 60
	}
	pMoveWindow.Call(b.gridHwnd, 18, 60, uintptr(w-36), uintptr(gridH), 1)
	pMoveWindow.Call(b.lblStat, 18, uintptr(h-26), uintptr(w-210), 20, 1)
	pMoveWindow.Call(b.lblVer, uintptr(w-180), uintptr(h-26), 115, 20, 1)
	pMoveWindow.Call(b.lnkGH, uintptr(w-62), uintptr(h-26), 48, 20, 1)
	b.layoutGrid()
}

func (b *board) rebuildSlots() {
	focus, _, _ := pGetFocus.Call()
	var focusID int
	for _, slot := range b.slots {
		if focus == slot.play || focus == slot.menu {
			focusID = slot.sound.ID
		}
		for _, handle := range []uintptr{slot.play, slot.key, slot.state, slot.menu} {
			pDestroyWindow.Call(handle)
		}
	}
	sounds := b.library.Sounds()
	b.slots = make([]slotWidgets, len(sounds))
	for i, sound := range sounds {
		key := library.FormatKey(sound.Key)
		if key == "" {
			key = "Sin atajo"
		}
		b.slots[i] = slotWidgets{
			sound: sound,
			play:  b.mkCtrl("BUTTON", sound.Name, bsOwnerDraw|wsTabStop|bsNotify, idSlotPlay, b.gridHwnd, b.fontBold),
			key:   b.mkCtrl("STATIC", key, ssLeft|ssEndEllip, 0, b.gridHwnd, b.fontSm),
			state: b.mkCtrl("STATIC", "", ssLeft|ssEndEllip, 0, b.gridHwnd, b.fontSm),
			menu:  b.mkCtrl("BUTTON", "Opciones", bsOwnerDraw|wsTabStop|bsNotify, idSlotMenu, b.gridHwnd, b.fontSm),
		}
	}
	b.layoutGrid()
	b.syncTransport()
	for _, slot := range b.slots {
		if focusID != 0 && slot.sound.ID == focusID {
			pSetFocus.Call(slot.play)
			break
		}
	}
}

const cardHeight int32 = 112

func (b *board) layoutGrid() {
	var rc rect
	pGetClientRect.Call(b.gridHwnd, uintptr(unsafe.Pointer(&rc)))
	w, h := rc.right, rc.bottom
	if w <= 0 || h <= 0 {
		return
	}
	const gap int32 = 12
	cols := max(1, min(4, (w-gap)/(170+gap)))
	cardWidth := max(1, (w-gap*(cols+1))/cols)
	rows := (int32(len(b.slots)) + cols - 1) / cols
	totalH := rows*(cardHeight+gap) + gap
	b.scrollY = max(0, min(b.scrollY, totalH-h))
	si := scrollInfo{cbSize: uint32(unsafe.Sizeof(scrollInfo{})), fMask: sifAll, nMax: totalH - 1, nPage: uint32(h), nPos: b.scrollY}
	pSetScrollInfo.Call(b.gridHwnd, sbVert, uintptr(unsafe.Pointer(&si)), 1)

	for i := range b.slots {
		slot := &b.slots[i]
		x := gap + int32(i)%cols*(cardWidth+gap)
		y := gap + int32(i)/cols*(cardHeight+gap) - b.scrollY
		slot.bounds = rect{x, y, x + cardWidth, y + cardHeight}
		pMoveWindow.Call(slot.key, uintptr(x+12), uintptr(y+13), uintptr(cardWidth-94), 18, 1)
		pMoveWindow.Call(slot.menu, uintptr(x+cardWidth-77), uintptr(y+9), 66, 25, 1)
		pMoveWindow.Call(slot.play, uintptr(x+11), uintptr(y+37), uintptr(cardWidth-22), 42, 1)
		pMoveWindow.Call(slot.state, uintptr(x+12), uintptr(y+83), uintptr(cardWidth-24), 18, 1)
	}
}

func (b *board) setStatus(message string) {
	pSetWindowTextW.Call(b.lblStat, uintptr(unsafe.Pointer(u16(message))))
	b.syncTransport()
}

func (b *board) syncTransport() {
	controls := boardview.Transport(b.playback.State())
	pEnableWindow.Call(b.btnStop, winBool(controls.StopEnabled))
	pEnableWindow.Call(b.btnPause, winBool(controls.PauseEnabled))
	pSetWindowTextW.Call(b.btnPause, uintptr(unsafe.Pointer(u16(controls.PauseLabel))))
	for _, slot := range b.slots {
		badge := boardview.Transport(b.playback.SoundState(slot.sound.ID)).Badge
		pSetWindowTextW.Call(slot.state, uintptr(unsafe.Pointer(u16(badge))))
		pInvalidateRect.Call(slot.play, 0, 1)
	}
	pInvalidateRect.Call(b.gridHwnd, 0, 1)
}

func winBool(enabled bool) uintptr {
	if enabled {
		return 1
	}
	return 0
}

func (b *board) mainWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmGetMinMaxInfo:
		b.setMinimumSize(lParam)
		return 0
	case wmSize:
		b.layoutMain()
		return 0
	case wmDropFiles:
		b.handleDrop(wParam)
		return 0
	case wmCtlColorSt:
		pSetBkMode.Call(wParam, 1)
		if lParam == b.lnkGH {
			pSetTextColor.Call(wParam, rgb(0xA7, 0x8B, 0xFA))
		} else if lParam == b.lblVer {
			pSetTextColor.Call(wParam, rgb(0x8F, 0x8F, 0x9E))
		} else {
			pSetTextColor.Call(wParam, rgb(0xF3, 0xF3, 0xF5))
		}
		return b.brBg
	case 0x002B: // WM_DRAWITEM
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmCommand:
		id := int(wParam & 0xFFFF)
		switch id {
		case idBtnImport:
			b.openImportDialog()
		case idBtnStop:
			b.playback.Stop()
			b.syncEditor()
			b.setStatus("Detenido")
		case idBtnPause:
			err := b.playback.TogglePause()
			b.setStatus(boardview.Message(boardview.PauseMessage(b.playback.State(), err), err))
		case idBtnVolume:
			b.openVolume()
		case idBtnSettings:
			b.openSettings()
		case idLinkGitHub:
			openURL(version.RepoURL)
		}
		return 0
	case wmAppWake:
		b.handleWake()
		return 0
	case wmClose:
		b.closing = true
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func (b *board) gridWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var rc rect
		pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), b.brBg)

		for _, slot := range b.slots {
			card := slot.bounds
			background, border := b.brCard, b.brBorder
			if b.playback.SoundState(slot.sound.ID).HasPlayback {
				background, border = b.brCardPl, b.brAccent
			}
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&card)), background)
			pFrameRect.Call(hdc, uintptr(unsafe.Pointer(&card)), border)
		}
		if len(b.slots) == 0 {
			pSetBkMode.Call(hdc, 1)
			pSetTextColor.Call(hdc, rgb(0xAB, 0xAB, 0xBA))
			pDrawTextW.Call(hdc, uintptr(unsafe.Pointer(u16("Arrastrá archivos WAV, MP3 u OGG acá para crear slots."))), ^uintptr(0), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingle)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmCtlColorSt:
		pSetBkMode.Call(wParam, 1)
		pSetTextColor.Call(wParam, rgb(0xF3, 0xF3, 0xF5))
		for _, s := range b.slots {
			if (lParam == s.key || lParam == s.state) && b.playback.SoundState(s.sound.ID).HasPlayback {
				return b.brCardPl
			}
		}
		return b.brCard
	case 0x002B: // WM_DRAWITEM
		b.drawButton(readDrawItem(lParam), true)
		return 1
	case wmVScroll:
		var si scrollInfo
		si.cbSize = uint32(unsafe.Sizeof(si))
		si.fMask = sifAll
		pGetScrollInfo.Call(hwnd, sbVert, uintptr(unsafe.Pointer(&si)))
		switch wParam & 0xFFFF {
		case sbLineUp:
			b.scrollY -= 32
		case sbLineDown:
			b.scrollY += 32
		case sbPageUp:
			b.scrollY -= int32(si.nPage)
		case sbPageDown:
			b.scrollY += int32(si.nPage)
		case sbThumbTrack:
			b.scrollY = si.nTrackPos
		}
		b.layoutGrid()
		pInvalidateRect.Call(hwnd, 0, 1)
		return 0
	case wmMouseWheel:
		delta := int16(wParam >> 16)
		if delta > 0 {
			b.scrollY -= 48
		} else {
			b.scrollY += 48
		}
		b.layoutGrid()
		pInvalidateRect.Call(hwnd, 0, 1)
		return 0
	case wmContextMenu:
		if index := b.slotIndex(wParam); index >= 0 {
			b.openClipMenu(index)
		}
		return 0
	case wmCommand:
		if index := b.slotIndex(lParam); index >= 0 {
			notification := wParam >> 16 & 0xFFFF
			switch notification {
			case 0: // BN_CLICKED
				if wParam&0xFFFF == idSlotPlay {
					b.playStatus(b.playback.PlayID(b.slots[index].sound.ID))
				} else {
					b.openClipMenu(index)
				}
			case 6: // BN_SETFOCUS
				b.revealSlot(index)
			}
		}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func (b *board) drawButton(dis *drawItemStruct, inGrid bool) {
	if dis == nil {
		return
	}
	background, border := b.brBtn, b.brBorder
	fg := rgb(0xF3, 0xF3, 0xF6)
	flags := uintptr(dtCenter | dtVCenter | dtSingle | dtEndEllip)
	textArea := dis.rcItem
	if dis.hwndItem == b.btnImp || dis.ctlID == idPanelSave {
		background = b.brPrim
	}
	if dis.ctlID == uint32(idSetTab+b.settingsPage) {
		background, border = b.brCardPl, b.brAccent
	}
	if inGrid && dis.ctlID == idSlotPlay {
		flags &^= dtCenter
		textArea.left += 8
		textArea.right -= 8
		background = b.brCard
		if index := b.slotIndex(dis.hwndItem); index >= 0 && b.playback.SoundState(b.slots[index].sound.ID).HasPlayback {
			background, border = b.brCardPl, b.brAccent
		}
	}
	if dis.itemState&0x0004 != 0 { // ODS_DISABLED
		fg = rgb(0x77, 0x77, 0x85)
	}
	pFillRect.Call(dis.hDC, uintptr(unsafe.Pointer(&dis.rcItem)), background)
	pFrameRect.Call(dis.hDC, uintptr(unsafe.Pointer(&dis.rcItem)), border)
	text := windowText(dis.hwndItem)
	pSetBkMode.Call(dis.hDC, 1)
	pSetTextColor.Call(dis.hDC, fg)
	pDrawTextW.Call(dis.hDC, uintptr(unsafe.Pointer(u16(text))), ^uintptr(0), uintptr(unsafe.Pointer(&textArea)), flags|0x0800)
	if dis.itemState&0x0010 != 0 { // ODS_FOCUS
		focus := dis.rcItem
		focus.left += 3
		focus.top += 3
		focus.right -= 3
		focus.bottom -= 3
		pDrawFocusRect.Call(dis.hDC, uintptr(unsafe.Pointer(&focus)))
	}
}

func (b *board) slotIndex(hwnd uintptr) int {
	if hwnd != 0 {
		for i, slot := range b.slots {
			if hwnd == slot.play || hwnd == slot.menu || hwnd == slot.key || hwnd == slot.state {
				return i
			}
		}
	}
	return -1
}

func (b *board) revealSlot(index int) {
	var rc rect
	pGetClientRect.Call(b.gridHwnd, uintptr(unsafe.Pointer(&rc)))
	card := b.slots[index].bounds
	if card.top < 0 {
		b.scrollY += card.top - 8
	} else if card.bottom > rc.bottom {
		b.scrollY += card.bottom - rc.bottom + 8
	} else {
		return
	}
	b.layoutGrid()
	pInvalidateRect.Call(b.gridHwnd, 0, 1)
}

func (b *board) openClipMenu(index int) {
	slot := b.slots[index]
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	defer pDestroyMenu.Call(menu)
	for _, item := range boardview.ClipMenu(index, len(b.slots)) {
		var flags uintptr
		if !item.Enabled {
			flags = 1 // MF_GRAYED
		}
		pAppendMenuW.Call(menu, flags, uintptr(item.Action), uintptr(unsafe.Pointer(u16(item.Label))))
	}
	var anchor rect
	pGetWindowRect.Call(slot.menu, uintptr(unsafe.Pointer(&anchor)))
	const returnCommand = 0x0100
	chosen, _, _ := pTrackPopupMenu.Call(menu, returnCommand|2, uintptr(anchor.left), uintptr(anchor.bottom), 0, b.hwnd, 0)
	action := boardview.ClipAction(chosen)
	switch action {
	case boardview.EditClip:
		b.openEdit(slot.sound)
	case boardview.BindClip:
		b.openCapture(slot.sound)
	case boardview.DuplicateClip:
		sound, err := b.library.Duplicate(slot.sound.ID)
		if err == nil {
			b.rebuildSlots()
			for i, item := range b.slots {
				if item.sound.ID == sound.ID {
					b.revealSlot(i)
					break
				}
			}
		}
		b.setStatus(boardview.Message(boardview.DuplicateMessage(sound, err), err))
	case boardview.MoveClipEarlier, boardview.MoveClipLater:
		b.moveSound(slot.sound.ID, action.Direction())
	case boardview.RemoveClip:
		err := b.playback.Remove(slot.sound.ID)
		b.rebuildSlots()
		if err != nil {
			b.setStatus(boardview.Message("No se pudo eliminar", err))
		} else {
			b.setStatus("Sonido eliminado")
		}
	}
}

func (b *board) openImportDialog() {
	paths, err := selectAudioFiles(b.hwnd)
	if err != nil {
		b.setStatus("No se pudo abrir el selector de audio: " + err.Error())
		return
	}
	if len(paths) > 0 {
		b.importPaths(paths)
	}
}

func (b *board) handleDrop(hDrop uintptr) {
	b.importPaths(droppedFiles(hDrop))
}

func (b *board) importPaths(paths []string) {
	result := b.library.Import(paths)
	if len(result.Sounds) > 0 {
		b.rebuildSlots()
	}
	b.setStatus(boardview.Message(boardview.ImportMessage(result), result.Err))
}

func (b *board) moveSound(id, direction int) {
	if err := b.library.Move(id, direction); err != nil {
		b.setStatus(boardview.Message("No se pudo mover el sonido", err))
		return
	}
	b.rebuildSlots()
	b.showSortMode()
}

func (b *board) openCapture(snd library.Sound) {
	if b.capDlg != 0 {
		pDestroyWindow.Call(b.capDlg)
	}
	b.capturing = true
	b.capSound = snd
	dlg, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(u16("LiveEngineCapWnd"))),
		uintptr(unsafe.Pointer(u16("Asignar atajo (LiveSplit)"))),
		0x80C80000|wsVisible, // WS_POPUP|WS_CAPTION|WS_SYSMENU|WS_VISIBLE
		220, 220, 420, 195, b.hwnd, 0, b.hInst, 0,
	)
	b.capDlg = dlg
	setDarkTitleBar(dlg)
	msg := b.mkCtrl("STATIC", "Presioná cualquier tecla o combinación...\n(F1–F12, Numpad, Ctrl/Alt/Shift + tecla · Esc cancela)", ssCenter, 0, dlg, b.fontBold)
	pMoveWindow.Call(msg, 18, 18, 370, 52, 1)
	b.capErr = b.mkCtrl("STATIC", "", ssCenter, 0, dlg, b.fontSm)
	pMoveWindow.Call(b.capErr, 18, 76, 370, 22, 1)
	cancelBtn := b.mkCtrl("BUTTON", "Cancelar", bsOwnerDraw, idCapCancel, dlg, b.fontNorm)
	pMoveWindow.Call(cancelBtn, 290, 110, 96, 32, 1)
	if snd.Key != "" {
		clrBtn := b.mkCtrl("BUTTON", "Quitar atajo", bsOwnerDraw, idCapClear, dlg, b.fontNorm)
		pMoveWindow.Call(clrBtn, 168, 110, 112, 32, 1)
	}
	pSetFocus.Call(dlg)
}

func (b *board) capWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmGetDlgCode:
		return dlgcWantAllKeys
	case wmKeyDown, wmSysKeyDown:
		vk := uint16(wParam)
		if vk == 0x1B { // Escape
			pDestroyWindow.Call(hwnd)
			return 0
		}
		if key := input.WindowShortcut(vk); key != "" {
			b.assignShortcut(hwnd, key)
		}
		return 0
	case wmCtlColorSt:
		pSetBkMode.Call(wParam, 1)
		if lParam == b.capErr {
			pSetTextColor.Call(wParam, rgb(0xFF, 0xAC, 0xAC))
		} else {
			pSetTextColor.Call(wParam, rgb(0xEE, 0xF3, 0xFF))
		}
		return b.brBg
	case 0x002B:
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmCommand:
		switch int(wParam & 0xFFFF) {
		case idCapCancel:
			pDestroyWindow.Call(hwnd)
		case idCapClear:
			b.assignShortcut(hwnd, "")
		}
		return 0
	case wmDestroy:
		b.capturing = false
		b.capDlg = 0
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func (b *board) assignShortcut(hwnd uintptr, key string) {
	id := b.capSound.ID
	sound, err := b.library.AssignShortcut(id, key)
	if err != nil {
		message := boardview.ShortcutError(err)
		pSetWindowTextW.Call(b.capErr, uintptr(unsafe.Pointer(u16(message))))
		return
	}
	b.rebuildSlots()
	b.setStatus(boardview.ShortcutMessage(sound))
	pDestroyWindow.Call(hwnd)
}

func (b *board) openSettings() {
	if b.setDlg != 0 {
		pShowWindow.Call(b.setDlg, swShow)
		return
	}
	dlg, _, _ := pCreateWindowExW.Call(wsExControlParent, uintptr(unsafe.Pointer(u16("LiveEngineSetWnd"))),
		uintptr(unsafe.Pointer(u16("Ajustes"))), 0x80C80000, 200, 160, 520, 355, b.hwnd, 0, b.hInst, 0)
	if dlg == 0 {
		b.setStatus("No se pudieron abrir los ajustes")
		return
	}
	b.setDlg = dlg
	setDarkTitleBar(dlg)
	for i, label := range []string{"General", "Reproducción", "Atajos"} {
		b.settingsTabs[i] = b.mkCtrl("BUTTON", label, bsOwnerDraw|wsTabStop, uintptr(idSetTab+i), dlg, b.fontNorm)
		moveControl(b.settingsTabs[i], 20+i*154, 16, 147, 33)
	}

	label := func(page int, text string, x, y, width int, font uintptr) {
		hwnd := b.mkCtrl("STATIC", text, ssLeft|ssEndEllip, 0, dlg, font)
		moveControl(hwnd, x, y, width, 25)
		b.settingsPages[page] = append(b.settingsPages[page], hwnd)
	}

	label(0, "Orden de los sonidos", 20, 75, 175, b.fontBold)
	b.setSort = b.mkCtrl("COMBOBOX", "", cbsDropDownL|wsTabStop, idSetSort, dlg, b.fontNorm)
	moveControl(b.setSort, 206, 70, 270, 150)
	b.settingsPages[0] = append(b.settingsPages[0], b.setSort)
	for _, option := range boardview.SortOptions() {
		pSendMessageW.Call(b.setSort, cbAddString, 0, uintptr(unsafe.Pointer(u16(option.Label))))
	}
	b.showSortMode()
	label(0, "Carpeta de audios", 20, 118, 425, b.fontBold)
	label(0, b.library.SoundsDir(), 20, 151, 330, b.fontSm)
	assets := b.mkCtrl("BUTTON", "Abrir carpeta", bsOwnerDraw|wsTabStop, idSetAssets, dlg, b.fontSm)
	moveControl(assets, 360, 146, 116, 31)
	b.settingsPages[0] = append(b.settingsPages[0], assets)
	label(0, "Versión instalada: v"+version.Version, 20, 198, 295, b.fontSm)
	repo := b.mkCtrl("BUTTON", "GitHub", bsOwnerDraw|wsTabStop, idSetGitHub, dlg, b.fontSm)
	moveControl(repo, 360, 190, 116, 31)
	b.settingsPages[0] = append(b.settingsPages[0], repo)

	label(1, "Al disparar un sonido", 20, 75, 450, b.fontBold)
	label(1, boardview.PlaybackPolicy, 20, 108, 450, b.fontNorm)

	label(2, "Atajos globales", 20, 75, 450, b.fontBold)
	b.setGlobal = b.mkCtrl("BUTTON", "Escuchar con la ventana minimizada", bsAutoCheck|wsTabStop, idSetGlobal, dlg, b.fontNorm)
	moveControl(b.setGlobal, 20, 106, 450, 31)
	pSendMessageW.Call(b.setGlobal, bmSetCheck, winBool(b.settings.GlobalHotkeys), 0)
	lastKey := b.lastKey
	if lastKey == "" {
		lastKey = "—"
	}
	b.setDiagLbl = b.mkCtrl("STATIC", "Última tecla detectada: "+lastKey, ssLeft|ssEndEllip, 0, dlg, b.fontSm)
	moveControl(b.setDiagLbl, 20, 148, 450, 25)
	b.settingsPages[2] = append(b.settingsPages[2], b.setGlobal, b.setDiagLbl)

	closeButton := b.mkCtrl("BUTTON", "Cerrar", bsOwnerDraw|wsTabStop, idSetClose, dlg, b.fontNorm)
	moveControl(closeButton, 384, 250, 92, 34)
	b.showSettingsPage(0)
	pShowWindow.Call(dlg, swShow)
	pSetFocus.Call(b.settingsTabs[0])
}

func (b *board) showSettingsPage(selected int) {
	b.settingsPage = selected
	for index, controls := range b.settingsPages {
		var show uintptr
		if index == selected {
			show = swShow
		}
		for _, hwnd := range controls {
			pShowWindow.Call(hwnd, show)
		}
		pInvalidateRect.Call(b.settingsTabs[index], 0, 1)
	}
}

func (b *board) showSortMode() {
	if b.setSort != 0 {
		for i, option := range boardview.SortOptions() {
			if option.Mode == b.library.SortMode() {
				pSendMessageW.Call(b.setSort, cbSetCurSel, uintptr(i), 0)
				return
			}
		}
	}
}

func (b *board) setWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmCtlColorSt, wmCtlColorBtn:
		pSetBkMode.Call(wParam, 1)
		pSetTextColor.Call(wParam, rgb(0xF3, 0xF3, 0xF5))
		return b.brBg
	case 0x002B:
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmCommand:
		id := int(wParam & 0xFFFF)
		code := int((wParam >> 16) & 0xFFFF)
		switch id {
		case idSetGlobal:
			chk, _, _ := pSendMessageW.Call(b.setGlobal, bmGetCheck, 0, 0)
			next := b.settings
			next.GlobalHotkeys = chk == bstChecked
			if err := next.Save(b.library.Dir()); err != nil {
				b.setStatus(boardview.Message("No se pudieron guardar los ajustes", err))
				pSendMessageW.Call(b.setGlobal, bmSetCheck, chk^bstChecked, 0)
			} else {
				b.settings = next
				b.restartInput()
			}
		case idSetSort:
			if code == cbnSelChange {
				sel, _, _ := pSendMessageW.Call(b.setSort, cbGetCurSel, 0, 0)
				options := boardview.SortOptions()
				if sel < uintptr(len(options)) {
					if err := b.library.SortBy(options[sel].Mode); err != nil {
						b.setStatus(boardview.Message("No se pudo cambiar el orden", err))
						b.showSortMode()
					} else {
						b.rebuildSlots()
					}
				}
			}
		case idSetAssets:
			openURL(b.library.SoundsDir())
		case idSetGitHub:
			openURL(version.RepoURL)
		case idSetTab, idSetTab + 1, idSetTab + 2:
			b.showSettingsPage(id - idSetTab)
		case idSetClose, 2:
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		b.setDlg = 0
		b.setSort = 0
		b.setDiagLbl = 0
		b.settingsPages = [3][]uintptr{}
		b.settingsTabs = [3]uintptr{}
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func (b *board) restartInput() {
	b.stopInput()
	if !b.settings.GlobalHotkeys {
		return
	}
	be := input.NewBackend(b.settings.InputBackend)
	inCtx, cancel := context.WithCancel(b.ctx)
	b.mu.Lock()
	b.inputCancel = cancel
	b.mu.Unlock()
	go func() {
		_ = be.Start(inCtx, func(ev input.KeyEvent) {
			select {
			case b.keyEvents <- ev:
				pPostMessageW.Call(b.hwnd, wmAppWake, 0, 0)
			default:
			}
		})
	}()
}

func (b *board) stopInput() {
	b.mu.Lock()
	cancel := b.inputCancel
	b.inputCancel = nil
	b.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (b *board) playStatus(sound library.Sound, err error) {
	b.setStatus(boardview.Message(boardview.PlayMessage(sound, err), err))
}

func (b *board) playShortcut(key string) bool {
	sound, found, err := b.playback.PlayShortcut(key)
	if found {
		b.playStatus(sound, err)
	}
	return found
}

func (b *board) handleWake() {
	for {
		select {
		case ev := <-b.keyEvents:
			if fmtKey := library.FormatKey(ev.Shortcut); fmtKey != "" {
				b.lastKey = fmtKey + " (rawinput)"
				if b.setDiagLbl != 0 {
					pSetWindowTextW.Call(b.setDiagLbl, uintptr(unsafe.Pointer(u16("Última tecla detectada: "+b.lastKey))))
				}
			}
			foreground, _, _ := pGetForegroundWindow.Call()
			if !b.capturing && foreground != b.hwnd {
				b.playShortcut(ev.Shortcut)
			}
		default:
			for _, result := range b.playback.Finished() {
				if result.Preview && result.Err != nil {
					b.regionError(result.Err)
				} else if !result.Preview {
					b.setStatus(boardview.Message(boardview.FinishMessage(result.Sound, result.Err), result.Err))
				}
			}
			b.syncEditor()
			b.syncTransport()
			return
		}
	}
}
