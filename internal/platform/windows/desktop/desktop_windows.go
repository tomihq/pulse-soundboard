//go:build windows

package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/audio"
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
	idSlotBase    = 2000 // + idx*10 + {0:play, 1:bind, 2:left, 3:right, 4:del}

	idCapCancel = 3001
	idCapClear  = 3002

	idSetGlobal = 4001
	idSetSort   = 4002
	idSetAssets = 4003
	idSetGitHub = 4004
	idSetClose  = 4005
)

type slotWidgets struct {
	sound library.Sound
	title uintptr
	play  uintptr
	key   uintptr
	left  uintptr
	right uintptr
	del   uintptr
}

type board struct {
	ctx      context.Context
	hInst    uintptr
	hwnd     uintptr
	gridHwnd uintptr
	btnImp   uintptr
	btnStop  uintptr
	btnSet   uintptr
	lblStat  uintptr
	lblVer   uintptr
	lnkGH    uintptr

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
	settings  library.Settings
	slots     []slotWidgets
	scrollY   int32
	activeID  int
	capturing bool

	mu          sync.Mutex
	worker      *windows.Worker
	mciActive   bool
	inputCancel context.CancelFunc
	keyEvents   chan input.KeyEvent
	doneEvents  chan struct{}
	lastKey     string

	capDlg   uintptr
	capSound library.Sound
	capErr   uintptr

	setDlg     uintptr
	setGlobal  uintptr
	setSort    uintptr
	setDiagLbl uintptr
}

func Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	lib, lock, err := windows.OpenLibrary()
	if err != nil {
		pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(err.Error()))), uintptr(unsafe.Pointer(u16("Live Engine Soundboard"))), mbOK|mbIconError)
		return err
	}
	defer lock.Close()

	hInst, _, _ := pGetModuleHandleW.Call(0)
	b := &board{
		ctx:        ctx,
		hInst:      hInst,
		library:    lib,
		settings:   lib.LoadSettings(),
		keyEvents:  make(chan input.KeyEvent, 32),
		doneEvents: make(chan struct{}, 8),
		fontNorm:   createUIFont(-15, false),
		fontBold:   createUIFont(-15, true),
		fontSm:     createUIFont(-13, false),
	}
	b.brBg, _, _ = pCreateSolidBrush.Call(rgb(0x10, 0x10, 0x12))
	b.brCard, _, _ = pCreateSolidBrush.Call(rgb(0x17, 0x17, 0x1B))
	b.brCardPl, _, _ = pCreateSolidBrush.Call(rgb(0x17, 0x1E, 0x2B))
	b.brBorder, _, _ = pCreateSolidBrush.Call(rgb(0x30, 0x30, 0x38))
	b.brAccent, _, _ = pCreateSolidBrush.Call(rgb(0x81, 0xA9, 0xF8))
	b.brBtn, _, _ = pCreateSolidBrush.Call(rgb(0x22, 0x22, 0x28))
	b.brPrim, _, _ = pCreateSolidBrush.Call(rgb(0xEE, 0xF0, 0xF6))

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
		uintptr(unsafe.Pointer(u16("Live Engine Soundboard"))),
		wsOverlappedWindow|wsClipChildren,
		100, 100, 880, 540,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW: %w", err)
	}
	b.hwnd = hwnd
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
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	b.stopInput()
	b.stopPlayback()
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

	classes := []struct {
		name string
		proc uintptr
		bg   uintptr
	}{
		{"LiveEngineMainWnd", mainProc, b.brBg},
		{"LiveEngineGridWnd", gridProc, b.brBg},
		{"LiveEngineCapWnd", capProc, b.brBg},
		{"LiveEngineSetWnd", setProc, b.brBg},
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
	b.btnStop = b.mkCtrl("BUTTON", "Detener", bsOwnerDraw|wsTabStop|wsDisabled, idBtnStop, b.hwnd, b.fontNorm)
	b.btnSet = b.mkCtrl("BUTTON", "⚙ Ajustes", bsOwnerDraw|wsTabStop, idBtnSettings, b.hwnd, b.fontNorm)

	b.gridHwnd = b.mkCtrl("LiveEngineGridWnd", "", wsVScroll|wsClipChildren, 0, b.hwnd, 0)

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
	pMoveWindow.Call(b.btnImp, 18, 14, 145, 34, 1)
	pMoveWindow.Call(b.btnStop, 171, 14, 92, 34, 1)
	pMoveWindow.Call(b.btnSet, uintptr(w-118), 14, 100, 34, 1)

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
	for _, s := range b.slots {
		for _, h := range []uintptr{s.title, s.play, s.key, s.left, s.right, s.del} {
			pDestroyWindow.Call(h)
		}
	}
	sounds := b.library.Sounds()
	b.slots = make([]slotWidgets, len(sounds))
	for i, snd := range sounds {
		base := uintptr(idSlotBase + i*10)
		keyLabel := library.FormatKey(snd.Key)
		if keyLabel == "" {
			keyLabel = "Asignar tecla..."
		}
		b.slots[i] = slotWidgets{
			sound: snd,
			title: b.mkCtrl("STATIC", snd.Name, ssLeft|ssEndEllip, 0, b.gridHwnd, b.fontBold),
			play:  b.mkCtrl("BUTTON", "Reproducir", bsOwnerDraw|wsTabStop, base+0, b.gridHwnd, b.fontNorm),
			key:   b.mkCtrl("BUTTON", keyLabel, bsOwnerDraw|wsTabStop, base+1, b.gridHwnd, b.fontNorm),
			left:  b.mkCtrl("BUTTON", "<", bsOwnerDraw, base+2, b.gridHwnd, b.fontSm),
			right: b.mkCtrl("BUTTON", ">", bsOwnerDraw, base+3, b.gridHwnd, b.fontSm),
			del:   b.mkCtrl("BUTTON", "x", bsOwnerDraw, base+4, b.gridHwnd, b.fontSm),
		}
	}
	b.layoutGrid()
	pInvalidateRect.Call(b.gridHwnd, 0, 1)
}

func (b *board) layoutGrid() {
	var rc rect
	pGetClientRect.Call(b.gridHwnd, uintptr(unsafe.Pointer(&rc)))
	w := rc.right - rc.left
	h := rc.bottom - rc.top
	if w <= 0 {
		return
	}
	const gap int32 = 12
	const cardW int32 = 190
	const cardH int32 = 124
	cols := (w - gap) / (cardW + gap)
	if cols < 1 {
		cols = 1
	}
	rows := (int32(len(b.slots)) + cols - 1) / cols
	totalH := rows*(cardH+gap) + gap
	maxScroll := totalH - h
	if maxScroll < 0 {
		maxScroll = 0
	}
	if b.scrollY > maxScroll {
		b.scrollY = maxScroll
	}
	if b.scrollY < 0 {
		b.scrollY = 0
	}
	si := scrollInfo{
		cbSize: uint32(unsafe.Sizeof(scrollInfo{})),
		fMask:  sifAll,
		nMin:   0,
		nMax:   totalH,
		nPage:  uint32(h),
		nPos:   b.scrollY,
	}
	pSetScrollInfo.Call(b.gridHwnd, sbVert, uintptr(unsafe.Pointer(&si)), 1)

	for i, s := range b.slots {
		col := int32(i) % cols
		row := int32(i) / cols
		x := gap + col*(cardW+gap)
		y := gap + row*(cardH+gap) - b.scrollY
		pMoveWindow.Call(s.title, uintptr(x+12), uintptr(y+12), uintptr(cardW-92), 22, 1)
		pMoveWindow.Call(s.left, uintptr(x+cardW-76), uintptr(y+10), 22, 22, 1)
		pMoveWindow.Call(s.right, uintptr(x+cardW-52), uintptr(y+10), 22, 22, 1)
		pMoveWindow.Call(s.del, uintptr(x+cardW-28), uintptr(y+10), 22, 22, 1)
		pMoveWindow.Call(s.play, uintptr(x+12), uintptr(y+44), uintptr(cardW-24), 30, 1)
		pMoveWindow.Call(s.key, uintptr(x+12), uintptr(y+82), uintptr(cardW-24), 30, 1)
	}
}

func (b *board) setStatus(msg string) {
	pSetWindowTextW.Call(b.lblStat, uintptr(unsafe.Pointer(u16(msg))))
	var enable uintptr
	if b.activeID != 0 {
		enable = 1
	}
	pEnableWindow.Call(b.btnStop, enable)
	pInvalidateRect.Call(b.btnStop, 0, 1)
	pInvalidateRect.Call(b.gridHwnd, 0, 1)
}

func (b *board) mainWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmSize:
		b.layoutMain()
		return 0
	case wmKeyDown, wmSysKeyDown:
		if !b.capturing {
			if sc := captureWinShortcut(uint16(wParam)); sc != "" {
				if snd, ok := b.library.ByKey(sc); ok {
					b.playSound(snd)
					return 0
				}
			}
		}
		return 0
	case wmDropFiles:
		b.handleDrop(wParam)
		return 0
	case wmCtlColorSt:
		pSetBkMode.Call(wParam, 1)
		if lParam == b.lnkGH {
			pSetTextColor.Call(wParam, rgb(0x81, 0xA9, 0xF8))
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
			b.stopPlayback()
			b.setStatus("Detenido")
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

		w := rc.right - rc.left
		const gap int32 = 12
		const cardW int32 = 190
		const cardH int32 = 124
		cols := (w - gap) / (cardW + gap)
		if cols < 1 {
			cols = 1
		}
		for i, s := range b.slots {
			col := int32(i) % cols
			row := int32(i) / cols
			x := gap + col*(cardW+gap)
			y := gap + row*(cardH+gap) - b.scrollY
			card := rect{x, y, x + cardW, y + cardH}
			bg := b.brCard
			br := b.brBorder
			if s.sound.ID == b.activeID {
				bg = b.brCardPl
				br = b.brAccent
			}
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&card)), bg)
			pFrameRect.Call(hdc, uintptr(unsafe.Pointer(&card)), br)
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
			if lParam == s.title && s.sound.ID == b.activeID {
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
	case wmCommand:
		id := int(wParam & 0xFFFF)
		if id >= idSlotBase {
			idx := (id - idSlotBase) / 10
			act := (id - idSlotBase) % 10
			if idx >= 0 && idx < len(b.slots) {
				snd := b.slots[idx].sound
				switch act {
				case 0:
					b.playSound(snd)
				case 1:
					b.openCapture(snd)
				case 2:
					if err := b.library.Move(snd.ID, -1); err == nil {
						b.settings.SortMode = "manual"
						_ = b.library.SaveSettings(b.settings)
						b.rebuildSlots()
					}
				case 3:
					if err := b.library.Move(snd.ID, 1); err == nil {
						b.settings.SortMode = "manual"
						_ = b.library.SaveSettings(b.settings)
						b.rebuildSlots()
					}
				case 4:
					if b.activeID == snd.ID {
						b.stopPlayback()
					}
					if err := b.library.Remove(snd.ID); err == nil {
						b.rebuildSlots()
						b.setStatus("Sonido eliminado")
					}
				}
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
	bg := b.brBtn
	fg := rgb(0xF3, 0xF3, 0xF5)
	if dis.hwndItem == b.btnImp {
		bg = b.brPrim
		fg = rgb(0x15, 0x15, 0x1A)
	}
	if (dis.itemState & 0x0004) != 0 { // ODS_DISABLED
		fg = rgb(0x77, 0x77, 0x85)
	}
	pFillRect.Call(dis.hDC, uintptr(unsafe.Pointer(&dis.rcItem)), bg)
	pFrameRect.Call(dis.hDC, uintptr(unsafe.Pointer(&dis.rcItem)), b.brBorder)
	buf := make([]uint16, 128)
	pSendMessageW.Call(dis.hwndItem, 0x000D, 128, uintptr(unsafe.Pointer(&buf[0]))) // WM_GETTEXT
	pSetBkMode.Call(dis.hDC, 1)
	pSetTextColor.Call(dis.hDC, fg)
	pDrawTextW.Call(dis.hDC, uintptr(unsafe.Pointer(&buf[0])), ^uintptr(0), uintptr(unsafe.Pointer(&dis.rcItem)), dtCenter|dtVCenter|dtSingle|dtEndEllip)
	_ = inGrid
}

func (b *board) openImportDialog() {
	buf := make([]uint16, 4096)
	filter, _ := syscall.UTF16FromString("Audio (WAV, MP3, OGG)\x00*.wav;*.mp3;*.ogg\x00Todos\x00*.*\x00\x00")
	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   b.hwnd,
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  u16("Importar audio"),
		flags:       ofnExplorer | ofnAllowMultiSel | ofnFileMustExist | ofnNoChangeDir,
	}
	ok, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return
	}
	var paths []string
	var parts []string
	start := 0
	for i := 0; i < len(buf); i++ {
		if buf[i] == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	if len(parts) == 1 {
		paths = parts
	} else if len(parts) > 1 {
		dir := parts[0]
		for _, f := range parts[1:] {
			paths = append(paths, filepath.Join(dir, f))
		}
	}
	b.importPaths(paths)
}

func (b *board) handleDrop(hDrop uintptr) {
	defer pDragFinish.Call(hDrop)
	count, _, _ := pDragQueryFileW.Call(hDrop, ^uintptr(0), 0, 0)
	var paths []string
	for i := uintptr(0); i < count; i++ {
		buf := make([]uint16, 512)
		n, _, _ := pDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), 512)
		if n > 0 {
			paths = append(paths, syscall.UTF16ToString(buf[:n]))
		}
	}
	b.importPaths(paths)
}

func (b *board) importPaths(paths []string) {
	var imported int
	var lastName string
	for _, p := range paths {
		snd, err := b.library.Add(p)
		if err != nil {
			continue
		}
		imported++
		lastName = snd.Name
	}
	if imported == 0 {
		b.setStatus("No se pudo importar audio (usá WAV, MP3 u OGG)")
		return
	}
	if b.settings.SortMode != "manual" {
		_ = b.library.SortBy(b.settings.SortMode)
	}
	b.rebuildSlots()
	if imported == 1 {
		b.setStatus("Importado: " + lastName)
	} else {
		b.setStatus(fmt.Sprintf("Importados %d audios", imported))
	}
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
		if sc := captureWinShortcut(vk); sc != "" {
			if other, taken := b.library.ByKey(sc); taken && other.ID != b.capSound.ID {
				pSetWindowTextW.Call(b.capErr, uintptr(unsafe.Pointer(u16(fmt.Sprintf("Ya asignado a %s", other.Name)))))
				return 0
			}
			b.capSound.Key = sc
			if err := b.library.Update(b.capSound); err == nil {
				b.rebuildSlots()
				b.setStatus(fmt.Sprintf("Atajo %s asignado a %s", library.FormatKey(sc), b.capSound.Name))
				pDestroyWindow.Call(hwnd)
			}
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
			b.capSound.Key = ""
			_ = b.library.Update(b.capSound)
			b.rebuildSlots()
			b.setStatus("Atajo quitado de " + b.capSound.Name)
			pDestroyWindow.Call(hwnd)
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

func (b *board) openSettings() {
	if b.setDlg != 0 {
		pShowWindow.Call(b.setDlg, swShow)
		return
	}
	dlg, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(u16("LiveEngineSetWnd"))),
		uintptr(unsafe.Pointer(u16("Ajustes"))),
		0x80C80000|wsVisible,
		200, 160, 470, 340, b.hwnd, 0, b.hInst, 0,
	)
	b.setDlg = dlg
	setDarkTitleBar(dlg)

	b.setGlobal = b.mkCtrl("BUTTON", "Escuchar teclas con la ventana minimizada (Raw Input)", bsAutoCheck, idSetGlobal, dlg, b.fontNorm)
	pMoveWindow.Call(b.setGlobal, 20, 20, 420, 26, 1)
	if b.settings.GlobalHotkeys {
		pSendMessageW.Call(b.setGlobal, bmSetCheck, bstChecked, 0)
	}

	diagTxt := "Última tecla detectada: " + b.lastKey
	if b.lastKey == "" {
		diagTxt = "Última tecla detectada: —"
	}
	b.setDiagLbl = b.mkCtrl("STATIC", diagTxt, ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(b.setDiagLbl, 20, 56, 420, 22, 1)

	sortTitle := b.mkCtrl("STATIC", "Orden de los sonidos:", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(sortTitle, 20, 92, 180, 24, 1)
	b.setSort = b.mkCtrl("COMBOBOX", "", cbsDropDownL, idSetSort, dlg, b.fontNorm)
	pMoveWindow.Call(b.setSort, 210, 90, 230, 140, 1)
	modes := []string{"Manual", "Nombre (A-Z)", "Más recientes", "Más antiguos"}
	keys := []string{"manual", "name", "recent", "oldest"}
	for i, m := range modes {
		pSendMessageW.Call(b.setSort, cbAddString, 0, uintptr(unsafe.Pointer(u16(m))))
		if keys[i] == b.settings.SortMode {
			pSendMessageW.Call(b.setSort, cbSetCurSel, uintptr(i), 0)
		}
	}

	asTitle := b.mkCtrl("STATIC", "Carpeta de audios (copia interna):", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(asTitle, 20, 136, 420, 22, 1)
	asPath := b.mkCtrl("STATIC", b.library.SoundsDir(), ssLeft|ssEndEllip, 0, dlg, b.fontSm)
	pMoveWindow.Call(asPath, 20, 162, 300, 22, 1)
	asBtn := b.mkCtrl("BUTTON", "Abrir carpeta", bsOwnerDraw, idSetAssets, dlg, b.fontNorm)
	pMoveWindow.Call(asBtn, 330, 156, 110, 30, 1)

	verLbl := b.mkCtrl("STATIC", "Versión instalada: v"+version.Version, ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(verLbl, 20, 214, 260, 22, 1)
	ghBtn := b.mkCtrl("STATIC", "GitHub (@tomihq)", ssLeft|ssNotify, idSetGitHub, dlg, b.fontSm)
	pMoveWindow.Call(ghBtn, 310, 214, 130, 22, 1)

	clsBtn := b.mkCtrl("BUTTON", "Cerrar", bsOwnerDraw, idSetClose, dlg, b.fontNorm)
	pMoveWindow.Call(clsBtn, 344, 256, 96, 32, 1)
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
			b.settings.GlobalHotkeys = chk == bstChecked
			_ = b.library.SaveSettings(b.settings)
			b.restartInput()
		case idSetSort:
			if code == cbnSelChange {
				sel, _, _ := pSendMessageW.Call(b.setSort, cbGetCurSel, 0, 0)
				keys := []string{"manual", "name", "recent", "oldest"}
				if int(sel) >= 0 && int(sel) < len(keys) {
					b.settings.SortMode = keys[sel]
					_ = b.library.SaveSettings(b.settings)
					if b.settings.SortMode != "manual" {
						_ = b.library.SortBy(b.settings.SortMode)
						b.rebuildSlots()
					}
				}
			}
		case idSetAssets:
			openURL(b.library.SoundsDir())
		case idSetGitHub:
			openURL(version.RepoURL)
		case idSetClose:
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		b.setDlg = 0
		b.setDiagLbl = 0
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
	be := input.NewBackend("rawinput")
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

func (b *board) playSound(snd library.Sound) {
	path := b.library.Path(snd)
	if _, err := os.Stat(path); err != nil {
		b.setStatus("No se pudo abrir " + snd.Name)
		return
	}
	b.stopPlayback()
	b.activeID = snd.ID
	b.setStatus("Reproduciendo: " + snd.Name)

	// Prefer WASAPI for 48kHz 16-bit WAV, fallback to winmm MCI for MP3/OGG/other WAVs.
	if strings.EqualFold(snd.Ext, ".wav") {
		if clip, err := audio.LoadWAV(path); err == nil {
			w, err := windows.StartWorker(clip, false, func() {
				select {
				case b.doneEvents <- struct{}{}:
					pPostMessageW.Call(b.hwnd, wmAppWake, 0, 0)
				default:
				}
			})
			if err == nil {
				b.mu.Lock()
				b.worker = w
				b.mu.Unlock()
				if _, err := w.Play(); err == nil {
					return
				}
			}
		}
	}

	b.mu.Lock()
	b.mciActive = true
	b.mu.Unlock()
	mciSend("close lesb_snd")
	mciSend(fmt.Sprintf(`open "%s" alias lesb_snd`, path))
	mciSend("play lesb_snd")
}

func (b *board) stopPlayback() {
	b.mu.Lock()
	w := b.worker
	b.worker = nil
	mci := b.mciActive
	b.mciActive = false
	b.mu.Unlock()
	if w != nil {
		_, _ = w.Stop()
		_ = w.Close()
	}
	if mci {
		mciSend("stop lesb_snd")
		mciSend("close lesb_snd")
	}
	b.activeID = 0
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
			if !b.capturing {
				if snd, ok := b.library.ByKey(ev.Shortcut); ok {
					b.playSound(snd)
				}
			}
		case <-b.doneEvents:
			b.stopPlayback()
			b.setStatus("Listo")
		default:
			return
		}
	}
}

func isKeyDown(vk int) bool {
	s, _, _ := pGetKeyState.Call(uintptr(vk))
	return (uint16(s) & 0x8000) != 0
}

func captureWinShortcut(vk uint16) string {
	switch vk {
	case 0x10, 0x11, 0x12, 0x5B, 0x5C, 0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5:
		return ""
	}
	base := winVKToName(vk)
	if base == "" {
		return ""
	}
	var parts []string
	if isKeyDown(0x11) {
		parts = append(parts, "ctrl")
	}
	if isKeyDown(0x12) {
		parts = append(parts, "alt")
	}
	if isKeyDown(0x10) {
		parts = append(parts, "shift")
	}
	if isKeyDown(0x5B) || isKeyDown(0x5C) {
		parts = append(parts, "super")
	}
	parts = append(parts, base)
	return strings.Join(parts, "+")
}

func winVKToName(vk uint16) string {
	switch {
	case vk >= 0x41 && vk <= 0x5A:
		return string(rune('a' + (vk - 0x41)))
	case vk >= 0x30 && vk <= 0x39:
		return string(rune('0' + (vk - 0x30)))
	case vk >= 0x70 && vk <= 0x7B:
		return fmt.Sprintf("f%d", vk-0x70+1)
	case vk >= 0x60 && vk <= 0x69:
		return fmt.Sprintf("kp_%d", vk-0x60)
	}
	switch vk {
	case 0x20:
		return "space"
	case 0x09:
		return "tab"
	case 0x2D:
		return "insert"
	case 0x2E:
		return "delete"
	case 0x24:
		return "home"
	case 0x23:
		return "end"
	case 0x21:
		return "pageup"
	case 0x22:
		return "pagedown"
	case 0x26:
		return "up"
	case 0x28:
		return "down"
	case 0x25:
		return "left"
	case 0x27:
		return "right"
	case 0x6A:
		return "kp_mul"
	case 0x6B:
		return "kp_add"
	case 0x6D:
		return "kp_sub"
	case 0x6E:
		return "kp_dec"
	case 0x6F:
		return "kp_div"
	case 0xBA:
		return ";"
	case 0xBB:
		return "="
	case 0xBC:
		return ","
	case 0xBD:
		return "-"
	case 0xBE:
		return "."
	case 0xBF:
		return "/"
	case 0xC0:
		return "`"
	case 0xDB:
		return "["
	case 0xDC:
		return "\\"
	case 0xDD:
		return "]"
	case 0xDE:
		return "'"
	}
	return ""
}
