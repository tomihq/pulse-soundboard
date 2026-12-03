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
	idBtnImport    = 1001
	idBtnStop      = 1002
	idBtnSettings  = 1003
	idLinkGitHub   = 1004
	idMasterSlider = 1005
	idSearch       = 1006
	idBtnVolume    = 1007
	idBtnPause     = 1008
	idSlotBase     = 2000 // + idx*10 + {0:play, 1:bind, 5:edit, 6:menu}

	idCapCancel = 3001
	idCapClear  = 3002

	idSetGlobal    = 4001
	idSetSort      = 4002
	idSetAssets    = 4003
	idSetGitHub    = 4004
	idSetClose     = 4005
	idSetPlayback  = 4006
	idSetStopKey   = 4007
	idSetLimiter   = 4008
	idSetMaxSounds = 4009
	idSetTabBase   = 4020

	idEditName     = 5001
	idEditVolume   = 5002
	idEditStart    = 5003
	idEditEnd      = 5004
	idEditFadeIn   = 5005
	idEditFadeOut  = 5006
	idEditLoop     = 5007
	idEditPreview  = 5008
	idEditReset    = 5009
	idEditSave     = 5010
	idEditCancel   = 5011
	idEditPlayback = 5012

	idVolumeMaster  = 6001
	idVolumeReset   = 6002
	idVolumeClose   = 6003
	idVolumeRowBase = 6100

	idContextEdit      = 7001
	idContextBind      = 7002
	idContextDuplicate = 7003
	idContextFolder    = 7004
	idContextMoveLeft  = 7005
	idContextMoveRight = 7006
	idContextRemove    = 7007
)

type slotWidgets struct {
	sound library.Sound
	title uintptr
	play  uintptr
	key   uintptr
	left  uintptr
	right uintptr
	del   uintptr
	edit  uintptr
	meta  uintptr
}

type volumeRow struct {
	sound     library.Sound
	title     uintptr
	slider    uintptr
	value     uintptr
	effective uintptr
}

type board struct {
	ctx         context.Context
	hInst       uintptr
	hwnd        uintptr
	gridHwnd    uintptr
	btnImp      uintptr
	btnStop     uintptr
	btnPause    uintptr
	btnSet      uintptr
	btnVolume   uintptr
	master      uintptr
	masterTitle uintptr
	masterVal   uintptr
	lblStat     uintptr
	lblVer      uintptr
	lnkGH       uintptr
	searchEdit  uintptr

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
	search    string
	scrollY   int32
	activeID  int
	paused    bool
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

	setDlg       uintptr
	setGlobal    uintptr
	setSort      uintptr
	setPlayback  uintptr
	setStopKey   uintptr
	setLimiter   uintptr
	setMaxSounds uintptr
	setMaxValue  uintptr
	setDiagLbl   uintptr
	setTabs      []uintptr
	setPage      int
	settingPages [5][]uintptr

	volumeDlg             uintptr
	volumeTitle           uintptr
	volumeMaster          uintptr
	volumeMasterValue     uintptr
	volumeHeaderName      uintptr
	volumeHeaderClip      uintptr
	volumeHeaderEffective uintptr
	volumeRows            []volumeRow
	volumeScrollY         int32

	editDlg         uintptr
	editSound       library.Sound
	editName        uintptr
	editVolume      uintptr
	editStart       uintptr
	editEnd         uintptr
	editFadeIn      uintptr
	editFadeOut     uintptr
	editLoop        uintptr
	editPlayback    uintptr
	editError       uintptr
	editStartLabel  uintptr
	editEndLabel    uintptr
	editTrimLabel   uintptr
	editVolumeLabel uintptr
}

func (b *board) addSettingsPage(page int, controls ...uintptr) {
	b.settingPages[page] = append(b.settingPages[page], controls...)
}

func (b *board) showSettingsPage(page int) {
	if page < 0 || page >= len(b.settingPages) {
		return
	}
	for i, controls := range b.settingPages {
		for _, control := range controls {
			show := uintptr(0)
			if i == page {
				show = swShow
			}
			pShowWindow.Call(control, show)
		}
	}
	b.setPage = page
	for _, tab := range b.setTabs {
		pInvalidateRect.Call(tab, 0, 1)
	}
}

func Run(ctx context.Context) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	icc := initCommonControls{size: uint32(unsafe.Sizeof(initCommonControls{})), icc: 4}
	if ok, _, err := pInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc))); ok == 0 {
		return fmt.Errorf("InitCommonControlsEx: %w", err)
	}

	lib, lock, err := windows.OpenLibrary()
	if err != nil {
		pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16(err.Error()))), uintptr(unsafe.Pointer(u16("Pulse Soundboard"))), mbOK|mbIconError)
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
	b.brBg, _, _ = pCreateSolidBrush.Call(rgb(0x0C, 0x0C, 0x0F))
	b.brCard, _, _ = pCreateSolidBrush.Call(rgb(0x14, 0x14, 0x18))
	b.brCardPl, _, _ = pCreateSolidBrush.Call(rgb(0x21, 0x1A, 0x31))
	b.brBorder, _, _ = pCreateSolidBrush.Call(rgb(0x29, 0x29, 0x31))
	b.brAccent, _, _ = pCreateSolidBrush.Call(rgb(0x9C, 0x7A, 0xFF))
	b.brBtn, _, _ = pCreateSolidBrush.Call(rgb(0x18, 0x18, 0x1E))
	b.brPrim, _, _ = pCreateSolidBrush.Call(rgb(0x79, 0x58, 0xCF))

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
		100, 100, 1040, 680,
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
	editProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.editWndProc(hwnd, uMsg, wParam, lParam)
	})
	volumeProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		return b.volumeWndProc(hwnd, uMsg, wParam, lParam)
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
		{"LiveEngineEditWnd", editProc, b.brBg},
		{"LiveEngineVolumeWnd", volumeProc, b.brBg},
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
	b.btnImp = b.mkCtrl("BUTTON", "＋ Add sound", bsOwnerDraw|wsTabStop, idBtnImport, b.hwnd, b.fontBold)
	b.btnStop = b.mkCtrl("BUTTON", "■ Stop all", bsOwnerDraw|wsTabStop|wsDisabled, idBtnStop, b.hwnd, b.fontNorm)
	b.btnPause = b.mkCtrl("BUTTON", "Pause", bsOwnerDraw|wsTabStop|wsDisabled, idBtnPause, b.hwnd, b.fontNorm)
	b.btnSet = b.mkCtrl("BUTTON", "⚙ Ajustes", bsOwnerDraw|wsTabStop, idBtnSettings, b.hwnd, b.fontNorm)
	b.btnVolume = b.mkCtrl("BUTTON", "Volume", bsOwnerDraw|wsTabStop, idBtnVolume, b.hwnd, b.fontNorm)
	b.masterTitle = b.mkCtrl("STATIC", "Master volume", ssLeft, 0, b.hwnd, b.fontSm)
	b.masterVal = b.mkCtrl("STATIC", fmt.Sprintf("%d%%", b.settings.MasterVolume), ssLeft, 0, b.hwnd, b.fontSm)
	b.master = b.mkCtrl("msctls_trackbar32", "", wsChild|wsVisible|tbsAutoTicks, idMasterSlider, b.hwnd, 0)
	pSendMessageW.Call(b.master, tbmSetRange, 1, uintptr(100)<<16)
	pSendMessageW.Call(b.master, tbmSetPos, 1, uintptr(b.settings.MasterVolume))
	b.searchEdit = b.mkCtrl("EDIT", "", esAutoHScroll|wsTabStop, idSearch, b.hwnd, b.fontNorm)
	pSendMessageW.Call(b.searchEdit, 0x1501, 1, uintptr(unsafe.Pointer(u16("Search sounds"))))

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
	pMoveWindow.Call(b.btnImp, 18, 14, 120, 36, 1)
	pMoveWindow.Call(b.masterTitle, 148, 12, 86, 18, 1)
	pMoveWindow.Call(b.masterVal, 235, 19, 35, 22, 1)
	pMoveWindow.Call(b.master, 270, 22, 145, 26, 1)
	pMoveWindow.Call(b.btnVolume, 420, 14, 76, 36, 1)
	pMoveWindow.Call(b.searchEdit, 506, 17, 190, 30, 1)
	pMoveWindow.Call(b.btnPause, uintptr(w-330), 14, 100, 36, 1)
	pMoveWindow.Call(b.btnStop, uintptr(w-220), 14, 100, 36, 1)
	pMoveWindow.Call(b.btnSet, uintptr(w-118), 14, 100, 36, 1)

	gridH := h - 72 - 34
	if gridH < 60 {
		gridH = 60
	}
	pMoveWindow.Call(b.gridHwnd, 18, 68, uintptr(w-36), uintptr(gridH), 1)
	pMoveWindow.Call(b.lblStat, 18, uintptr(h-26), uintptr(w-210), 20, 1)
	pMoveWindow.Call(b.lblVer, uintptr(w-180), uintptr(h-26), 115, 20, 1)
	pMoveWindow.Call(b.lnkGH, uintptr(w-62), uintptr(h-26), 48, 20, 1)
	b.layoutGrid()
}

func (b *board) rebuildSlots() {
	for _, s := range b.slots {
		for _, h := range []uintptr{s.title, s.play, s.key, s.left, s.right, s.del, s.edit, s.meta} {
			if h != 0 {
				pDestroyWindow.Call(h)
			}
		}
	}
	sounds := b.library.Sounds()
	b.slots = make([]slotWidgets, 0, len(sounds))
	for _, snd := range sounds {
		if b.search != "" && !strings.Contains(strings.ToLower(snd.Name), strings.ToLower(b.search)) {
			continue
		}
		i := len(b.slots)
		base := uintptr(idSlotBase + i*10)
		keyLabel := library.FormatKey(snd.Key)
		if keyLabel == "" {
			keyLabel = "Asignar tecla..."
		}
		volText := fmt.Sprintf("Clip %d%%  ·  Effective %d%%", snd.Volume, library.EffectiveVolume(b.settings.MasterVolume, snd.Volume))
		slot := slotWidgets{
			sound: snd,
			title: b.mkCtrl("STATIC", snd.Name, ssLeft|ssEndEllip, 0, b.gridHwnd, b.fontBold),
			play:  b.mkCtrl("BUTTON", "▶  Play", bsOwnerDraw|wsTabStop, base+0, b.gridHwnd, b.fontNorm),
			key:   b.mkCtrl("BUTTON", keyLabel, bsOwnerDraw|wsTabStop, base+1, b.gridHwnd, b.fontNorm),
			del:   b.mkCtrl("BUTTON", "⋯", bsOwnerDraw, base+6, b.gridHwnd, b.fontSm),
			edit:  b.mkCtrl("BUTTON", "Edit sound", bsOwnerDraw|wsTabStop, base+5, b.gridHwnd, b.fontSm),
			meta:  b.mkCtrl("STATIC", volText, ssLeft|ssEndEllip, 0, b.gridHwnd, b.fontSm),
		}
		b.slots = append(b.slots, slot)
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
	const cardH int32 = 154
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
		pMoveWindow.Call(s.title, uintptr(x+12), uintptr(y+12), uintptr(cardW-52), 22, 1)
		pMoveWindow.Call(s.del, uintptr(x+cardW-34), uintptr(y+10), 22, 22, 1)
		pMoveWindow.Call(s.play, uintptr(x+12), uintptr(y+42), uintptr(cardW-24), 28, 1)
		pMoveWindow.Call(s.key, uintptr(x+12), uintptr(y+76), uintptr(cardW-24), 28, 1)
		pMoveWindow.Call(s.edit, uintptr(x+12), uintptr(y+110), uintptr(cardW-24), 26, 1)
		pMoveWindow.Call(s.meta, uintptr(x+12), uintptr(y+136), uintptr(cardW-24), 14, 1)
	}
}

func (b *board) setStatus(msg string) {
	pSetWindowTextW.Call(b.lblStat, uintptr(unsafe.Pointer(u16(msg))))
	var enable uintptr
	if b.activeID != 0 {
		enable = 1
	}
	pEnableWindow.Call(b.btnStop, enable)
	pEnableWindow.Call(b.btnPause, enable)
	pSetWindowTextW.Call(b.btnPause, uintptr(unsafe.Pointer(u16(map[bool]string{true: "Resume", false: "Pause"}[b.paused]))))
	pInvalidateRect.Call(b.btnPause, 0, 1)
	pInvalidateRect.Call(b.btnStop, 0, 1)
	pInvalidateRect.Call(b.gridHwnd, 0, 1)
}

func (b *board) showContextMenu(sound library.Sound) {
	menu, _, _ := pCreatePopupMenu.Call()
	if menu == 0 {
		b.setStatus("No se pudo abrir el menú del sonido")
		return
	}
	defer pDestroyMenu.Call(menu)
	items := []struct {
		id   uintptr
		text string
	}{
		{idContextEdit, "Edit sound"},
		{idContextBind, "Set hotkey"},
		{idContextDuplicate, "Duplicate"},
		{idContextFolder, "Show in folder"},
	}
	for _, item := range items {
		pAppendMenuW.Call(menu, mfString, item.id, uintptr(unsafe.Pointer(u16(item.text))))
	}
	pAppendMenuW.Call(menu, mfSeparator, 0, 0)
	pAppendMenuW.Call(menu, mfString, idContextMoveLeft, uintptr(unsafe.Pointer(u16("Move left"))))
	pAppendMenuW.Call(menu, mfString, idContextMoveRight, uintptr(unsafe.Pointer(u16("Move right"))))
	pAppendMenuW.Call(menu, mfString, idContextRemove, uintptr(unsafe.Pointer(u16("Remove"))))
	var point struct{ x, y int32 }
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	selected, _, _ := pTrackPopupMenu.Call(menu, tpmReturnCmd, uintptr(point.x), uintptr(point.y), 0, b.hwnd, 0)
	switch selected {
	case idContextEdit:
		b.openEdit(sound)
	case idContextBind:
		b.openCapture(sound)
	case idContextDuplicate:
		b.duplicateSound(sound)
	case idContextFolder:
		openURL(b.library.SoundsDir())
	case idContextMoveLeft:
		b.moveSound(sound, -1)
	case idContextMoveRight:
		b.moveSound(sound, 1)
	case idContextRemove:
		b.removeSound(sound)
	}
}

func (b *board) duplicateSound(sound library.Sound) {
	duplicate, err := b.library.Add(b.library.Path(sound))
	if err != nil {
		b.setStatus("No se pudo duplicar el sonido: " + err.Error())
		return
	}
	duplicate.Name += " copy"
	duplicate.Volume = sound.Volume
	duplicate.StartMs = sound.StartMs
	duplicate.EndMs = sound.EndMs
	duplicate.FadeInMs = sound.FadeInMs
	duplicate.FadeOutMs = sound.FadeOutMs
	duplicate.Loop = sound.Loop
	duplicate.PlaybackMode = sound.PlaybackMode
	if err := b.library.Update(duplicate); err != nil {
		b.setStatus("Se copió el audio, pero no se pudo guardar su configuración: " + err.Error())
		return
	}
	b.rebuildSlots()
	b.setStatus("Sonido duplicado: " + duplicate.Name)
}

func (b *board) moveSound(sound library.Sound, direction int) {
	if err := b.library.Move(sound.ID, direction); err != nil {
		b.setStatus("No se pudo mover el sonido: " + err.Error())
		return
	}
	b.settings.SortMode = "manual"
	if err := b.library.SaveSettings(b.settings); err != nil {
		b.setStatus("No se pudo guardar el orden: " + err.Error())
		return
	}
	b.rebuildSlots()
}

func (b *board) removeSound(sound library.Sound) {
	if b.activeID == sound.ID {
		b.stopPlayback()
	}
	if err := b.library.Remove(sound.ID); err != nil {
		b.setStatus("No se pudo eliminar el sonido: " + err.Error())
		return
	}
	b.rebuildSlots()
	b.setStatus("Sonido eliminado")
}

func (b *board) openVolume() {
	if b.volumeDlg != 0 {
		pShowWindow.Call(b.volumeDlg, swShow)
		return
	}
	dlg, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(u16("LiveEngineVolumeWnd"))),
		uintptr(unsafe.Pointer(u16("Volume"))),
		wsOverlappedWindow|wsVScroll|wsVisible,
		220, 100, 680, 610, b.hwnd, 0, b.hInst, 0,
	)
	if dlg == 0 {
		b.setStatus("No se pudo abrir la vista de volumen")
		return
	}
	b.volumeDlg = dlg
	b.volumeScrollY = 0
	setDarkTitleBar(dlg)
	pEnableWindow.Call(b.hwnd, 0)
	b.volumeTitle = b.mkCtrl("STATIC", "Master volume", ssLeft, 0, dlg, b.fontBold)
	b.volumeMaster = b.makeTrackbar(dlg, idVolumeMaster, 20, 42, 610, 30, 100, b.settings.MasterVolume)
	b.volumeMasterValue = b.mkCtrl("STATIC", "", ssLeft, 0, dlg, b.fontSm)
	reset := b.mkCtrl("BUTTON", "Reset all to 100%", bsOwnerDraw|wsTabStop, idVolumeReset, dlg, b.fontNorm)
	pMoveWindow.Call(reset, 500, 82, 130, 30, 1)
	b.volumeHeaderName = b.mkCtrl("STATIC", "Sound", ssLeft, 0, dlg, b.fontBold)
	b.volumeHeaderClip = b.mkCtrl("STATIC", "Clip volume", ssLeft, 0, dlg, b.fontBold)
	b.volumeHeaderEffective = b.mkCtrl("STATIC", "Effective", ssLeft, 0, dlg, b.fontBold)

	b.volumeRows = nil
	for i, sound := range b.library.Sounds() {
		base := uintptr(idVolumeRowBase + i*4)
		row := volumeRow{
			sound:     sound,
			slider:    b.makeTrackbar(dlg, base, 0, 0, 0, 24, 100, sound.Volume),
			value:     b.mkCtrl("STATIC", "", ssLeft, 0, dlg, b.fontSm),
			effective: b.mkCtrl("STATIC", "", ssLeft, 0, dlg, b.fontSm),
		}
		row.title = b.mkCtrl("STATIC", sound.Name, ssLeft|ssEndEllip, 0, dlg, b.fontNorm)
		b.volumeRows = append(b.volumeRows, row)
	}
	closeBtn := b.mkCtrl("BUTTON", "Close", bsOwnerDraw|wsTabStop, idVolumeClose, dlg, b.fontNorm)
	pMoveWindow.Call(closeBtn, 540, 535, 90, 30, 1)
	b.layoutVolume()
	b.updateVolumeRows()
	pShowWindow.Call(dlg, swShow)
	pUpdateWindow.Call(dlg)
}

func (b *board) layoutVolume() {
	if b.volumeDlg == 0 {
		return
	}
	var rc rect
	pGetClientRect.Call(b.volumeDlg, uintptr(unsafe.Pointer(&rc)))
	width := rc.right - rc.left
	if width < 360 {
		width = 360
	}
	pMoveWindow.Call(b.volumeTitle, 20, 16, 200, 22, 1)
	pMoveWindow.Call(b.volumeMaster, 20, 42, uintptr(width-100), 30, 1)
	pMoveWindow.Call(b.volumeMasterValue, uintptr(width-72), 47, 52, 22, 1)
	pMoveWindow.Call(b.volumeHeaderName, 20, 122, 220, 22, 1)
	pMoveWindow.Call(b.volumeHeaderClip, 250, 122, 190, 22, 1)
	pMoveWindow.Call(b.volumeHeaderEffective, 445, 122, 140, 22, 1)
	const rowTop int32 = 150
	const rowHeight int32 = 42
	page := rc.bottom - rc.top
	total := rowTop + int32(len(b.volumeRows))*rowHeight + 20
	maxScroll := total - page
	if maxScroll < 0 {
		maxScroll = 0
	}
	if b.volumeScrollY > maxScroll {
		b.volumeScrollY = maxScroll
	}
	for i, row := range b.volumeRows {
		y := rowTop + int32(i)*rowHeight - b.volumeScrollY
		pMoveWindow.Call(row.title, 20, uintptr(y+4), 220, 22, 1)
		pMoveWindow.Call(row.slider, 250, uintptr(y), 190, 28, 1)
		pMoveWindow.Call(row.value, 445, uintptr(y+4), 60, 22, 1)
		pMoveWindow.Call(row.effective, 510, uintptr(y+4), 120, 22, 1)
	}
	si := scrollInfo{
		cbSize: uint32(unsafe.Sizeof(scrollInfo{})),
		fMask:  sifAll,
		nMin:   0,
		nMax:   total,
		nPage:  uint32(page),
		nPos:   b.volumeScrollY,
	}
	pSetScrollInfo.Call(b.volumeDlg, sbVert, uintptr(unsafe.Pointer(&si)), 1)
}

func (b *board) updateVolumeRows() {
	master := b.settings.MasterVolume
	pSetWindowTextW.Call(b.volumeMasterValue, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", master)))))
	for i := range b.volumeRows {
		row := &b.volumeRows[i]
		clip := intValue(row.slider)
		pSetWindowTextW.Call(row.value, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", clip)))))
		effective := library.EffectiveVolume(master, clip)
		pSetWindowTextW.Call(row.effective, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", effective)))))
	}
}

func (b *board) volumeWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmSize:
		b.layoutVolume()
		return 0
	case wmHScroll:
		if lParam == b.volumeMaster {
			pos, _, _ := pSendMessageW.Call(b.volumeMaster, tbmGetPos, 0, 0)
			pSendMessageW.Call(b.master, tbmSetPos, 1, pos)
			b.saveMasterVolume()
			b.updateVolumeRows()
			return 0
		}
		for i := range b.volumeRows {
			row := &b.volumeRows[i]
			if lParam != row.slider {
				continue
			}
			row.sound.Volume = intValue(row.slider)
			if err := b.library.Update(row.sound); err != nil {
				b.setStatus("No se pudo guardar el volumen del clip: " + err.Error())
				return 0
			}
			b.updateVolumeRows()
			b.rebuildSlots()
			b.setStatus("Volumen actualizado: " + row.sound.Name)
			return 0
		}
		return 0
	case wmVScroll:
		var si scrollInfo
		si.cbSize = uint32(unsafe.Sizeof(si))
		si.fMask = sifAll
		pGetScrollInfo.Call(hwnd, sbVert, uintptr(unsafe.Pointer(&si)))
		switch wParam & 0xFFFF {
		case sbLineUp:
			b.volumeScrollY -= 28
		case sbLineDown:
			b.volumeScrollY += 28
		case sbPageUp:
			b.volumeScrollY -= int32(si.nPage)
		case sbPageDown:
			b.volumeScrollY += int32(si.nPage)
		case sbThumbTrack:
			b.volumeScrollY = si.nTrackPos
		}
		b.layoutVolume()
		return 0
	case wmCtlColorSt, wmCtlColorEdit, wmCtlColorBtn:
		pSetBkMode.Call(wParam, 1)
		pSetTextColor.Call(wParam, rgb(0xF3, 0xF3, 0xF5))
		pSetBkColor.Call(wParam, rgb(0x14, 0x14, 0x18))
		return b.brBg
	case 0x002B:
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmCommand:
		switch int(wParam & 0xFFFF) {
		case idVolumeReset:
			pSendMessageW.Call(b.volumeMaster, tbmSetPos, 1, 100)
			pSendMessageW.Call(b.master, tbmSetPos, 1, 100)
			b.saveMasterVolume()
			for i := range b.volumeRows {
				row := &b.volumeRows[i]
				row.sound.Volume = 100
				if err := b.library.Update(row.sound); err != nil {
					b.setStatus("No se pudieron restablecer todos los volúmenes: " + err.Error())
					b.updateVolumeRows()
					return 0
				}
				pSendMessageW.Call(row.slider, tbmSetPos, 1, 100)
			}
			b.updateVolumeRows()
			b.rebuildSlots()
			b.setStatus("Volúmenes de los clips restablecidos")
		case idVolumeClose:
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		b.volumeDlg = 0
		b.volumeTitle = 0
		b.volumeMasterValue = 0
		b.volumeRows = nil
		b.volumeMaster = 0
		b.volumeHeaderName = 0
		b.volumeHeaderClip = 0
		b.volumeHeaderEffective = 0
		b.volumeScrollY = 0
		pEnableWindow.Call(b.hwnd, 1)
		pSetFocus.Call(b.hwnd)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func (b *board) saveMasterVolume() {
	pos, _, _ := pSendMessageW.Call(b.master, tbmGetPos, 0, 0)
	if pos > 100 {
		pos = 100
	}
	b.settings.MasterVolume = int(pos)
	pSetWindowTextW.Call(b.masterVal, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", pos)))))
	if err := b.library.SaveSettings(b.settings); err != nil {
		b.setStatus("No se pudo guardar el volumen general: " + err.Error())
		return
	}
	b.rebuildSlots()
	b.setStatus(fmt.Sprintf("Master volume: %d%%", pos))
}

func (b *board) mainWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmSize:
		b.layoutMain()
		return 0
	case wmKeyDown, wmSysKeyDown:
		if !b.capturing {
			if sc := captureWinShortcut(uint16(wParam)); sc != "" {
				if sc == library.NormalizeKey(b.settings.StopHotkey) {
					b.stopPlayback()
					b.setStatus("Todos los sonidos detenidos")
					return 0
				}
				if snd, ok := b.library.ByKey(sc); ok {
					b.playSound(snd)
					return 0
				}
			}
		}
		return 0
	case wmHScroll:
		if lParam == b.master {
			b.saveMasterVolume()
		}
		return 0
	case wmDropFiles:
		b.handleDrop(wParam)
		return 0
	case wmCtlColorSt, wmCtlColorEdit:
		pSetBkMode.Call(wParam, 1)
		pSetBkColor.Call(wParam, rgb(0x14, 0x14, 0x18))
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
		code := int((wParam >> 16) & 0xFFFF)
		if id >= idSetTabBase && id < idSetTabBase+5 {
			b.showSettingsPage(id - idSetTabBase)
			return 0
		}
		switch id {
		case idBtnImport:
			b.openImportDialog()
		case idBtnStop:
			b.stopPlayback()
			b.setStatus("Detenido")
		case idBtnPause:
			b.togglePause()
		case idBtnSettings:
			b.openSettings()
		case idBtnVolume:
			b.openVolume()
		case idSearch:
			if code == enChange {
				b.search = strings.TrimSpace(controlText(b.searchEdit))
				b.rebuildSlots()
			}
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
		const cardH int32 = 154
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
					b.removeSound(snd)
				case 5:
					b.openEdit(snd)
				case 6:
					b.showContextMenu(snd)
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

func (b *board) makeTrackbar(parent uintptr, id uintptr, x, y, width, height, maxValue, pos int) uintptr {
	bar := b.mkCtrl("msctls_trackbar32", "", tbsAutoTicks, id, parent, 0)
	rangeValue := uintptr(uint32(maxValue) << 16)
	pSendMessageW.Call(bar, tbmSetRange, 1, rangeValue)
	pSendMessageW.Call(bar, tbmSetPos, 1, uintptr(pos))
	pMoveWindow.Call(bar, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 1)
	return bar
}

func (b *board) editLabel(parent uintptr, text string, x, y, width, height int, font uintptr) uintptr {
	h := b.mkCtrl("STATIC", text, ssLeft|ssEndEllip, 0, parent, font)
	pMoveWindow.Call(h, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 1)
	return h
}

func (b *board) openEdit(sound library.Sound) {
	if b.editDlg != 0 {
		pShowWindow.Call(b.editDlg, swShow)
		return
	}
	b.editSound = sound
	dlg, _, _ := pCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(u16("LiveEngineEditWnd"))),
		uintptr(unsafe.Pointer(u16("Edit sound"))),
		0x80C80000|wsVisible,
		180, 90, 590, 660, b.hwnd, 0, b.hInst, 0,
	)
	if dlg == 0 {
		b.setStatus("No se pudo abrir el editor de sonido")
		return
	}
	b.editDlg = dlg
	setDarkTitleBar(dlg)
	pEnableWindow.Call(b.hwnd, 0)

	b.editLabel(dlg, "Configure how this sound is played.", 22, 16, 520, 20, b.fontSm)
	b.editLabel(dlg, "Sound name", 22, 48, 120, 20, b.fontBold)
	b.editName = b.mkCtrl("EDIT", sound.Name, esAutoHScroll|wsTabStop, idEditName, dlg, b.fontNorm)
	pMoveWindow.Call(b.editName, 22, 70, 530, 30, 1)
	b.editLabel(dlg, sound.Name+sound.Ext+"  ·  Original audio is preserved", 22, 108, 530, 20, b.fontSm)
	b.editLabel(dlg, "Preview & trim", 22, 138, 220, 22, b.fontBold)
	preview := b.mkCtrl("BUTTON", "▶  Preview", bsOwnerDraw|wsTabStop, idEditPreview, dlg, b.fontNorm)
	pMoveWindow.Call(preview, 434, 132, 118, 32, 1)

	b.editStartLabel = b.editLabel(dlg, "", 22, 238, 245, 20, b.fontSm)
	b.editEndLabel = b.editLabel(dlg, "", 300, 238, 250, 20, b.fontSm)
	b.editTrimLabel = b.editLabel(dlg, "", 22, 166, 530, 18, b.fontSm)
	endPos := sound.EndMs
	if endPos <= 0 || endPos > 60000 {
		endPos = 60000
	}
	b.editStart = b.makeTrackbar(dlg, idEditStart, 22, 256, 245, 32, 60000, sound.StartMs)
	b.editEnd = b.makeTrackbar(dlg, idEditEnd, 300, 256, 252, 32, 60000, endPos)
	b.editLabel(dlg, "Clip volume", 22, 302, 180, 20, b.fontBold)
	b.editVolume = b.makeTrackbar(dlg, idEditVolume, 22, 324, 500, 32, 100, sound.Volume)
	b.editVolumeLabel = b.editLabel(dlg, "", 525, 324, 40, 28, b.fontSm)

	b.editFadeIn = b.mkCtrl("BUTTON", "Fade in", bsAutoCheck|wsTabStop, idEditFadeIn, dlg, b.fontNorm)
	b.editFadeOut = b.mkCtrl("BUTTON", "Fade out", bsAutoCheck|wsTabStop, idEditFadeOut, dlg, b.fontNorm)
	b.editLoop = b.mkCtrl("BUTTON", "Loop", bsAutoCheck|wsTabStop, idEditLoop, dlg, b.fontNorm)
	pMoveWindow.Call(b.editFadeIn, 22, 370, 120, 26, 1)
	pMoveWindow.Call(b.editFadeOut, 150, 370, 120, 26, 1)
	pMoveWindow.Call(b.editLoop, 278, 370, 100, 26, 1)
	if sound.FadeInMs > 0 {
		pSendMessageW.Call(b.editFadeIn, bmSetCheck, bstChecked, 0)
	}
	if sound.FadeOutMs > 0 {
		pSendMessageW.Call(b.editFadeOut, bmSetCheck, bstChecked, 0)
	}
	if sound.Loop {
		pSendMessageW.Call(b.editLoop, bmSetCheck, bstChecked, 0)
	}
	b.editLabel(dlg, "When triggered while playing", 22, 410, 220, 22, b.fontBold)
	b.editPlayback = b.mkCtrl("COMBOBOX", "", cbsDropDownL|wsTabStop, idEditPlayback, dlg, b.fontNorm)
	pMoveWindow.Call(b.editPlayback, 260, 406, 292, 120, 1)
	playbackLabels := []string{"Use global", "Overlap", "Interrupt", "Ignore", "Queue"}
	playbackModes := []string{"", "overlap", "interrupt", "ignore", "queue"}
	playbackSelection := 0
	for i, label := range playbackLabels {
		pSendMessageW.Call(b.editPlayback, cbAddString, 0, uintptr(unsafe.Pointer(u16(label))))
		if playbackModes[i] == sound.PlaybackMode {
			playbackSelection = i
		}
	}
	pSendMessageW.Call(b.editPlayback, cbSetCurSel, uintptr(playbackSelection), 0)
	b.editLabel(dlg, "Original audio is preserved. Changes only affect playback.", 22, 446, 530, 20, b.fontSm)
	b.editError = b.editLabel(dlg, "", 22, 474, 530, 24, b.fontSm)
	b.editLabel(dlg, "Waveform is illustrative · fades are supported for compatible WAV files.", 22, 500, 530, 18, b.fontSm)
	reset := b.mkCtrl("BUTTON", "Reset trim", bsOwnerDraw|wsTabStop, idEditReset, dlg, b.fontNorm)
	cancel := b.mkCtrl("BUTTON", "Cancel", bsOwnerDraw|wsTabStop, idEditCancel, dlg, b.fontNorm)
	save := b.mkCtrl("BUTTON", "Save changes", bsOwnerDraw|wsTabStop, idEditSave, dlg, b.fontBold)
	pMoveWindow.Call(reset, 22, 554, 115, 34, 1)
	pMoveWindow.Call(cancel, 328, 554, 100, 34, 1)
	pMoveWindow.Call(save, 438, 554, 114, 34, 1)
	b.updateEditLabels()
	pInvalidateRect.Call(dlg, 0, 1)
}

func (b *board) updateEditLabels() {
	start, _, _ := pSendMessageW.Call(b.editStart, tbmGetPos, 0, 0)
	end, _, _ := pSendMessageW.Call(b.editEnd, tbmGetPos, 0, 0)
	volume, _, _ := pSendMessageW.Call(b.editVolume, tbmGetPos, 0, 0)
	pSetWindowTextW.Call(b.editStartLabel, uintptr(unsafe.Pointer(u16(fmt.Sprintf("Start · %.1fs", float64(start)/1000)))))
	pSetWindowTextW.Call(b.editEndLabel, uintptr(unsafe.Pointer(u16(fmt.Sprintf("End · %.1fs", float64(end)/1000)))))
	pSetWindowTextW.Call(b.editTrimLabel, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%.2fs selected", float64(end-start)/1000)))))
	pSetWindowTextW.Call(b.editVolumeLabel, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d%%", volume)))))
	pInvalidateRect.Call(b.editDlg, 0, 1)
}

func controlText(hwnd uintptr) string {
	buf := make([]uint16, 512)
	pSendMessageW.Call(hwnd, 0x000D, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	return syscall.UTF16ToString(buf)
}

func (b *board) editWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var wave rect
		wave.left, wave.top, wave.right, wave.bottom = 22, 188, 552, 228
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&wave)), b.brCard)
		start, _, _ := pSendMessageW.Call(b.editStart, tbmGetPos, 0, 0)
		end, _, _ := pSendMessageW.Call(b.editEnd, tbmGetPos, 0, 0)
		for x := wave.left + 4; x < wave.right-4; x += 6 {
			peak := int32(7 + ((x*37 + x/7*13) % 28))
			bar := rect{left: x, right: x + 3, top: (wave.top + wave.bottom - peak) / 2, bottom: (wave.top + wave.bottom + peak) / 2}
			brush := b.brBorder
			progress := uint64(x-wave.left) * 60000 / uint64(wave.right-wave.left)
			if progress >= uint64(start) && progress <= uint64(end) {
				brush = b.brAccent
			}
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&bar)), brush)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmHScroll:
		b.updateEditLabels()
		return 0
	case wmCtlColorSt, wmCtlColorEdit, wmCtlColorBtn:
		pSetBkMode.Call(wParam, 1)
		pSetTextColor.Call(wParam, rgb(0xF1, 0xF0, 0xF7))
		pSetBkColor.Call(wParam, rgb(0x14, 0x14, 0x18))
		return b.brCard
	case 0x002B:
		b.drawButton(readDrawItem(lParam), false)
		return 1
	case wmCommand:
		switch int(wParam & 0xFFFF) {
		case idEditPreview:
			draft := b.editSound
			draft.Name = controlText(b.editName)
			draft.Volume = intValue(b.editVolume)
			draft.StartMs = intValue(b.editStart)
			draft.EndMs = intValue(b.editEnd)
			if draft.EndMs >= 60000 {
				draft.EndMs = 0
			}
			draft.FadeInMs = 0
			draft.FadeOutMs = 0
			if isChecked(b.editFadeIn) {
				draft.FadeInMs = 100
			}
			if isChecked(b.editFadeOut) {
				draft.FadeOutMs = 100
			}
			draft.Loop = isChecked(b.editLoop)
			mode, _, _ := pSendMessageW.Call(b.editPlayback, cbGetCurSel, 0, 0)
			modes := []string{"", "overlap", "interrupt", "ignore", "queue"}
			if int(mode) >= 0 && int(mode) < len(modes) {
				draft.PlaybackMode = modes[mode]
			}
			b.playSound(draft)
		case idEditReset:
			pSendMessageW.Call(b.editStart, tbmSetPos, 1, 0)
			pSendMessageW.Call(b.editEnd, tbmSetPos, 1, 60000)
			b.updateEditLabels()
		case idEditSave:
			sound := b.editSound
			sound.Name = controlText(b.editName)
			sound.Volume = intValue(b.editVolume)
			sound.StartMs = intValue(b.editStart)
			sound.EndMs = intValue(b.editEnd)
			if sound.EndMs >= 60000 {
				sound.EndMs = 0
			}
			sound.FadeInMs, sound.FadeOutMs = 0, 0
			if isChecked(b.editFadeIn) {
				sound.FadeInMs = 100
			}
			if isChecked(b.editFadeOut) {
				sound.FadeOutMs = 100
			}
			sound.Loop = isChecked(b.editLoop)
			mode, _, _ := pSendMessageW.Call(b.editPlayback, cbGetCurSel, 0, 0)
			modes := []string{"", "overlap", "interrupt", "ignore", "queue"}
			if int(mode) >= 0 && int(mode) < len(modes) {
				sound.PlaybackMode = modes[mode]
			}
			if err := b.library.Update(sound); err != nil {
				pSetWindowTextW.Call(b.editError, uintptr(unsafe.Pointer(u16(err.Error()))))
				return 0
			}
			b.rebuildSlots()
			b.setStatus("Cambios guardados: " + sound.Name)
			pDestroyWindow.Call(hwnd)
		case idEditCancel:
			pDestroyWindow.Call(hwnd)
		}
		return 0
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		b.editDlg = 0
		b.editPlayback = 0
		pEnableWindow.Call(b.hwnd, 1)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return r
}

func intValue(hwnd uintptr) int {
	value, _, _ := pSendMessageW.Call(hwnd, tbmGetPos, 0, 0)
	return int(value)
}

func isChecked(hwnd uintptr) bool {
	value, _, _ := pSendMessageW.Call(hwnd, bmGetCheck, 0, 0)
	return value == bstChecked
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
			if sc == library.NormalizeKey(b.settings.StopHotkey) {
				pSetWindowTextW.Call(b.capErr, uintptr(unsafe.Pointer(u16("Esa combinación está asignada a Detener todos los sonidos"))))
				return 0
			}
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
		uintptr(unsafe.Pointer(u16("Playback settings"))),
		0x80C80000|wsVisible,
		200, 160, 520, 530, b.hwnd, 0, b.hInst, 0,
	)
	b.setDlg = dlg
	setDarkTitleBar(dlg)
	b.setTabs = nil
	b.settingPages = [5][]uintptr{}
	tabLabels := []string{"General", "Playback", "Audio output", "Hotkeys", "Appearance"}
	tabWidths := []int{74, 80, 100, 75, 92}
	tabX := 20
	for i, label := range tabLabels {
		tab := b.mkCtrl("BUTTON", label, bsOwnerDraw|wsTabStop, uintptr(idSetTabBase+i), dlg, b.fontSm)
		pMoveWindow.Call(tab, uintptr(tabX), 16, uintptr(tabWidths[i]), 30, 1)
		b.setTabs = append(b.setTabs, tab)
		tabX += tabWidths[i] + 4
	}

	b.setGlobal = b.mkCtrl("BUTTON", "Escuchar teclas con la ventana minimizada (Raw Input)", bsAutoCheck, idSetGlobal, dlg, b.fontNorm)
	pMoveWindow.Call(b.setGlobal, 20, 70, 420, 26, 1)
	b.addSettingsPage(3, b.setGlobal)
	if b.settings.GlobalHotkeys {
		pSendMessageW.Call(b.setGlobal, bmSetCheck, bstChecked, 0)
	}

	playTitle := b.mkCtrl("STATIC", "Playback behavior", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(playTitle, 20, 70, 250, 22, 1)
	b.addSettingsPage(1, playTitle)
	playDesc := b.mkCtrl("STATIC", "When a sound is triggered while another is playing", ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(playDesc, 20, 96, 300, 22, 1)
	b.addSettingsPage(1, playDesc)
	b.setPlayback = b.mkCtrl("COMBOBOX", "", cbsDropDownL|wsTabStop, idSetPlayback, dlg, b.fontNorm)
	pMoveWindow.Call(b.setPlayback, 320, 90, 170, 140, 1)
	b.addSettingsPage(1, b.setPlayback)
	playModes := []string{"Overlap", "Interrupt", "Ignore", "Queue"}
	playKeys := []string{"overlap", "interrupt", "ignore", "queue"}
	for i, mode := range playModes {
		pSendMessageW.Call(b.setPlayback, cbAddString, 0, uintptr(unsafe.Pointer(u16(mode))))
		if playKeys[i] == b.settings.PlaybackMode {
			pSendMessageW.Call(b.setPlayback, cbSetCurSel, uintptr(i), 0)
		}
	}

	stopTitle := b.mkCtrl("STATIC", "Stop all sounds hotkey (leave empty to disable):", ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(stopTitle, 20, 108, 300, 22, 1)
	b.addSettingsPage(3, stopTitle)
	b.setStopKey = b.mkCtrl("EDIT", library.FormatKey(b.settings.StopHotkey), esAutoHScroll|wsTabStop, idSetStopKey, dlg, b.fontNorm)
	pMoveWindow.Call(b.setStopKey, 320, 104, 170, 26, 1)
	b.addSettingsPage(3, b.setStopKey)
	output := b.mkCtrl("STATIC", "Output device: Default system device", ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(output, 20, 82, 470, 22, 1)
	b.addSettingsPage(2, output)

	b.setLimiter = b.mkCtrl("BUTTON", "Limiter · prevent clipping when sounds overlap", bsAutoCheck|wsTabStop, idSetLimiter, dlg, b.fontNorm)
	pMoveWindow.Call(b.setLimiter, 20, 132, 470, 24, 1)
	b.addSettingsPage(1, b.setLimiter)
	if b.settings.Limiter {
		pSendMessageW.Call(b.setLimiter, bmSetCheck, bstChecked, 0)
	}
	maxTitle := b.mkCtrl("STATIC", "Max simultaneous sounds", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(maxTitle, 20, 170, 220, 22, 1)
	b.addSettingsPage(1, maxTitle)
	b.setMaxSounds = b.makeTrackbar(dlg, idSetMaxSounds, 250, 234, 210, 28, 32, b.settings.MaxSounds)
	pSendMessageW.Call(b.setMaxSounds, tbmSetRange, 1, uintptr(1|(32<<16)))
	pMoveWindow.Call(b.setMaxSounds, 250, 168, 210, 28, 1)
	b.setMaxValue = b.mkCtrl("STATIC", fmt.Sprintf("%d", b.settings.MaxSounds), ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(b.setMaxValue, 470, 172, 30, 20, 1)
	b.addSettingsPage(1, b.setMaxSounds, b.setMaxValue)

	diagTxt := "Última tecla detectada: " + b.lastKey
	if b.lastKey == "" {
		diagTxt = "Última tecla detectada: —"
	}
	b.setDiagLbl = b.mkCtrl("STATIC", diagTxt, ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(b.setDiagLbl, 20, 138, 470, 22, 1)
	b.addSettingsPage(3, b.setDiagLbl)

	sortTitle := b.mkCtrl("STATIC", "Orden de los sonidos:", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(sortTitle, 20, 70, 180, 24, 1)
	b.addSettingsPage(0, sortTitle)
	b.setSort = b.mkCtrl("COMBOBOX", "", cbsDropDownL, idSetSort, dlg, b.fontNorm)
	pMoveWindow.Call(b.setSort, 210, 66, 280, 140, 1)
	b.addSettingsPage(0, b.setSort)
	modes := []string{"Manual", "Nombre (A-Z)", "Más recientes", "Más antiguos"}
	keys := []string{"manual", "name", "recent", "oldest"}
	for i, m := range modes {
		pSendMessageW.Call(b.setSort, cbAddString, 0, uintptr(unsafe.Pointer(u16(m))))
		if keys[i] == b.settings.SortMode {
			pSendMessageW.Call(b.setSort, cbSetCurSel, uintptr(i), 0)
		}
	}

	asTitle := b.mkCtrl("STATIC", "Carpeta de audios (copia interna):", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(asTitle, 20, 124, 420, 22, 1)
	b.addSettingsPage(0, asTitle)
	asPath := b.mkCtrl("STATIC", b.library.SoundsDir(), ssLeft|ssEndEllip, 0, dlg, b.fontSm)
	pMoveWindow.Call(asPath, 20, 150, 300, 22, 1)
	b.addSettingsPage(0, asPath)
	asBtn := b.mkCtrl("BUTTON", "Abrir carpeta", bsOwnerDraw, idSetAssets, dlg, b.fontNorm)
	pMoveWindow.Call(asBtn, 340, 144, 150, 30, 1)
	b.addSettingsPage(0, asBtn)

	verLbl := b.mkCtrl("STATIC", "Versión instalada: v"+version.Version, ssLeft, 0, dlg, b.fontSm)
	pMoveWindow.Call(verLbl, 20, 208, 260, 22, 1)
	b.addSettingsPage(0, verLbl)
	ghBtn := b.mkCtrl("STATIC", "GitHub (@tomihq)", ssLeft|ssNotify, idSetGitHub, dlg, b.fontSm)
	pMoveWindow.Call(ghBtn, 330, 208, 160, 22, 1)
	b.addSettingsPage(0, ghBtn)

	themeTitle := b.mkCtrl("STATIC", "Theme", ssLeft, 0, dlg, b.fontBold)
	pMoveWindow.Call(themeTitle, 20, 70, 200, 22, 1)
	b.addSettingsPage(4, themeTitle)
	theme := b.mkCtrl("COMBOBOX", "", cbsDropDownL, 0, dlg, b.fontNorm)
	pSendMessageW.Call(theme, cbAddString, 0, uintptr(unsafe.Pointer(u16("Dark"))))
	pSendMessageW.Call(theme, cbSetCurSel, 0, 0)
	pEnableWindow.Call(theme, 0)
	pMoveWindow.Call(theme, 20, 98, 200, 120, 1)
	b.addSettingsPage(4, theme)

	clsBtn := b.mkCtrl("BUTTON", "Cerrar", bsOwnerDraw, idSetClose, dlg, b.fontNorm)
	pMoveWindow.Call(clsBtn, 394, 438, 96, 32, 1)
	b.showSettingsPage(0)
}

func (b *board) setWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmHScroll:
		if lParam == b.setMaxSounds {
			b.settings.MaxSounds = intValue(b.setMaxSounds)
			pSetWindowTextW.Call(b.setMaxValue, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d", b.settings.MaxSounds)))))
			if err := b.library.SaveSettings(b.settings); err != nil {
				b.setStatus("No se pudo guardar el límite de sonidos: " + err.Error())
			}
		}
		return 0
	case wmCtlColorSt, wmCtlColorEdit, wmCtlColorBtn:
		pSetBkMode.Call(wParam, 1)
		pSetTextColor.Call(wParam, rgb(0xF3, 0xF3, 0xF5))
		pSetBkColor.Call(wParam, rgb(0x14, 0x14, 0x18))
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
			if err := b.library.SaveSettings(b.settings); err != nil {
				b.setStatus("No se pudieron guardar los ajustes: " + err.Error())
				return 0
			}
			b.restartInput()
		case idSetLimiter:
			b.settings.Limiter = isChecked(b.setLimiter)
			if err := b.library.SaveSettings(b.settings); err != nil {
				b.setStatus("No se pudo guardar el limitador: " + err.Error())
			}
		case idSetSort:
			if code == cbnSelChange {
				sel, _, _ := pSendMessageW.Call(b.setSort, cbGetCurSel, 0, 0)
				keys := []string{"manual", "name", "recent", "oldest"}
				if int(sel) >= 0 && int(sel) < len(keys) {
					b.settings.SortMode = keys[sel]
					if err := b.library.SaveSettings(b.settings); err != nil {
						b.setStatus("No se pudo guardar el orden: " + err.Error())
						return 0
					}
					if b.settings.SortMode != "manual" {
						_ = b.library.SortBy(b.settings.SortMode)
						b.rebuildSlots()
					}
				}
			}
		case idSetPlayback:
			if code == cbnSelChange {
				sel, _, _ := pSendMessageW.Call(b.setPlayback, cbGetCurSel, 0, 0)
				modes := []string{"overlap", "interrupt", "ignore", "queue"}
				if int(sel) >= 0 && int(sel) < len(modes) {
					b.settings.PlaybackMode = modes[sel]
					if err := b.library.SaveSettings(b.settings); err != nil {
						b.setStatus("No se pudo guardar la reproducción: " + err.Error())
					}
				}
			}
		case idSetStopKey:
			if code == enKillFocus {
				raw := controlText(b.setStopKey)
				normalized := library.NormalizeKey(raw)
				if raw != "" && normalized == "" {
					b.setStatus("Atajo de detener no compatible")
					pSetWindowTextW.Call(b.setStopKey, uintptr(unsafe.Pointer(u16(library.FormatKey(b.settings.StopHotkey)))))
					return 0
				}
				if normalized != "" {
					if sound, exists := b.library.ByKey(normalized); exists {
						b.setStatus("El atajo ya está asignado a " + sound.Name)
						pSetWindowTextW.Call(b.setStopKey, uintptr(unsafe.Pointer(u16(library.FormatKey(b.settings.StopHotkey)))))
						return 0
					}
				}
				b.settings.StopHotkey = normalized
				if err := b.library.SaveSettings(b.settings); err != nil {
					b.setStatus("No se pudo guardar el atajo: " + err.Error())
					return 0
				}
				b.restartInput()
				b.setStatus("Atajo para detener sonidos actualizado")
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
		b.setPlayback = 0
		b.setStopKey = 0
		b.setLimiter = 0
		b.setMaxSounds = 0
		b.setMaxValue = 0
		b.setTabs = nil
		b.settingPages = [5][]uintptr{}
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
			clip, err = clip.Process(snd.StartMs, snd.EndMs,
				library.EffectiveVolume(b.settings.MasterVolume, snd.Volume), snd.FadeInMs, snd.FadeOutMs)
			if err != nil {
				b.setStatus("No se pudo recortar " + snd.Name + ": " + err.Error())
				return
			}
			w, err := windows.StartWorker(clip, snd.Loop, func() {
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
	if snd.FadeInMs > 0 || snd.FadeOutMs > 0 {
		b.setStatus("Fade in/out no está disponible con este formato o dispositivo de audio")
		return
	}

	b.mu.Lock()
	b.mciActive = true
	b.mu.Unlock()
	mciSend("close lesb_snd")
	if err := mciSend(fmt.Sprintf(`open "%s" alias lesb_snd`, path)); err != nil {
		b.stopPlayback()
		b.setStatus("No se pudo abrir " + snd.Name + ": " + err.Error())
		return
	}
	volume := library.EffectiveVolume(b.settings.MasterVolume, snd.Volume) * 10
	if err := mciSend(fmt.Sprintf("setaudio lesb_snd volume to %d", volume)); err != nil {
		b.stopPlayback()
		b.setStatus("No se pudo ajustar el volumen de " + snd.Name + ": " + err.Error())
		return
	}
	play := "play lesb_snd"
	if snd.StartMs > 0 {
		play += fmt.Sprintf(" from %d", snd.StartMs)
	}
	if snd.EndMs > 0 {
		play += fmt.Sprintf(" to %d", snd.EndMs)
	}
	if snd.Loop {
		play += " repeat"
	}
	if err := mciSend(play); err != nil {
		b.setStatus("No se pudo reproducir " + snd.Name + ": " + err.Error())
	}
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
	b.paused = false
}

func (b *board) togglePause() {
	if b.activeID == 0 {
		b.setStatus("No hay ningún sonido para pausar")
		return
	}
	b.mu.Lock()
	w := b.worker
	mci := b.mciActive
	paused := b.paused
	b.mu.Unlock()
	var err error
	if w != nil {
		var accepted bool
		if paused {
			accepted, err = w.Resume()
		} else {
			accepted, err = w.Pause()
		}
		if err == nil && !accepted {
			err = fmt.Errorf("audio worker command queue is full")
		}
	} else if mci {
		command := "pause lesb_snd"
		if paused {
			command = "resume lesb_snd"
		}
		err = mciSend(command)
	} else {
		err = fmt.Errorf("no active audio backend")
	}
	if err != nil {
		b.setStatus("No se pudo pausar o reanudar el sonido: " + err.Error())
		return
	}
	b.paused = !paused
	if b.paused {
		b.setStatus("Reproducción pausada")
	} else {
		b.setStatus("Reproducción reanudada")
	}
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
				if library.NormalizeKey(ev.Shortcut) == library.NormalizeKey(b.settings.StopHotkey) {
					b.stopPlayback()
					b.setStatus("Todos los sonidos detenidos")
					continue
				}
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
