//go:build windows

package desktop

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsVScroll          = 0x00200000
	wsClipChildren     = 0x02000000
	wsTabStop          = 0x00010000
	wsDisabled         = 0x08000000

	bsPushButton  = 0x00000000
	bsOwnerDraw   = 0x0000000B
	bsAutoCheck   = 0x00000003
	cbsDropDownL  = 0x0003
	cbsDropDown   = 0x0002
	esAutoHScroll = 0x0080
	tbsAutoTicks  = 0x0001

	ssLeft     = 0x00000000
	ssCenter   = 0x00000001
	ssEndEllip = 0x0000C000
	ssNotify   = 0x00000100

	wmCreate       = 0x0001
	wmDestroy      = 0x0002
	wmSize         = 0x0005
	wmHScroll      = 0x0114
	wmSetFocus     = 0x0007
	wmPaint        = 0x000F
	wmClose        = 0x0010
	wmQuit         = 0x0012
	wmEraseBkgnd   = 0x0014
	wmSetFont      = 0x0030
	wmGetDlgCode   = 0x0087
	wmKeyDown      = 0x0100
	wmSysKeyDown   = 0x0104
	wmCommand      = 0x0111
	wmVScroll      = 0x0115
	wmCtlColorSt   = 0x0138
	wmCtlColorEdit = 0x0133
	wmCtlColorBtn  = 0x0135
	wmMouseWheel   = 0x020A
	wmContextMenu  = 0x007B
	wmDropFiles    = 0x0233
	wmApp          = 0x8000
	wmAppWake      = wmApp + 1

	dlgcWantAllKeys = 0x0004
	swShow          = 5
	sbVert          = 1
	sbThumbTrack    = 5
	sbLineUp        = 0
	sbLineDown      = 1
	sbPageUp        = 2
	sbPageDown      = 3
	sifAll          = 0x0017

	cbAddString  = 0x0143
	cbSetCurSel  = 0x014E
	cbGetCurSel  = 0x0147
	cbGetCount   = 0x0146
	cbnSelChange = 1
	enKillFocus  = 0x0200
	enChange     = 0x0300
	tbmGetPos    = 0x0400
	tbmSetPos    = 0x0405
	tbmSetRange  = 0x0406
	bmGetCheck   = 0x00F0
	bmSetCheck   = 0x00F1
	bstChecked   = 1
	tpmReturnCmd = 0x0100
	mfString     = 0x0000
	mfSeparator  = 0x0800

	ofnAllowMultiSel = 0x00000200
	ofnExplorer      = 0x00080000
	ofnFileMustExist = 0x00001000
	ofnNoChangeDir   = 0x00000008

	mbOK        = 0x00000000
	mbIconError = 0x00000010
	gwlpUser    = -21
	idcArrow    = 32512
	dtCenter    = 0x0001
	dtVCenter   = 0x0004
	dtSingle    = 0x0020
	dtWordBreak = 0x0010
	dtEndEllip  = 0x00008000
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	winmm    = syscall.NewLazyDLL("winmm.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")

	pGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
	pRtlMoveMemory        = kernel32.NewProc("RtlMoveMemory")
	pRegisterClassExW     = user32.NewProc("RegisterClassExW")
	pCreateWindowExW      = user32.NewProc("CreateWindowExW")
	pDestroyWindow        = user32.NewProc("DestroyWindow")
	pShowWindow           = user32.NewProc("ShowWindow")
	pUpdateWindow         = user32.NewProc("UpdateWindow")
	pDefWindowProcW       = user32.NewProc("DefWindowProcW")
	pGetMessageW          = user32.NewProc("GetMessageW")
	pTranslateMessage     = user32.NewProc("TranslateMessage")
	pDispatchMessageW     = user32.NewProc("DispatchMessageW")
	pPostMessageW         = user32.NewProc("PostMessageW")
	pPostQuitMessage      = user32.NewProc("PostQuitMessage")
	pSendMessageW         = user32.NewProc("SendMessageW")
	pSetWindowTextW       = user32.NewProc("SetWindowTextW")
	pGetClientRect        = user32.NewProc("GetClientRect")
	pMoveWindow           = user32.NewProc("MoveWindow")
	pInvalidateRect       = user32.NewProc("InvalidateRect")
	pBeginPaint           = user32.NewProc("BeginPaint")
	pEndPaint             = user32.NewProc("EndPaint")
	pFillRect             = user32.NewProc("FillRect")
	pFrameRect            = user32.NewProc("FrameRect")
	pDrawTextW            = user32.NewProc("DrawTextW")
	pLoadCursorW          = user32.NewProc("LoadCursorW")
	pLoadIconW            = user32.NewProc("LoadIconW")
	pEnableWindow         = user32.NewProc("EnableWindow")
	pGetCursorPos         = user32.NewProc("GetCursorPos")
	pCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	pAppendMenuW          = user32.NewProc("AppendMenuW")
	pTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	pDestroyMenu          = user32.NewProc("DestroyMenu")
	pSetFocus             = user32.NewProc("SetFocus")
	pSetScrollInfo        = user32.NewProc("SetScrollInfo")
	pGetScrollInfo        = user32.NewProc("GetScrollInfo")
	pMessageBoxW          = user32.NewProc("MessageBoxW")
	pGetKeyState          = user32.NewProc("GetKeyState")
	pSetWindowLongPtrW    = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW    = user32.NewProc("GetWindowLongPtrW")
	pCreateSolidBrush     = gdi32.NewProc("CreateSolidBrush")
	pCreateFontW          = gdi32.NewProc("CreateFontW")
	pDeleteObject         = gdi32.NewProc("DeleteObject")
	pSetBkMode            = gdi32.NewProc("SetBkMode")
	pSetTextColor         = gdi32.NewProc("SetTextColor")
	pSetBkColor           = gdi32.NewProc("SetBkColor")
	pDragAcceptFiles      = shell32.NewProc("DragAcceptFiles")
	pDragQueryFileW       = shell32.NewProc("DragQueryFileW")
	pDragFinish           = shell32.NewProc("DragFinish")
	pShellExecuteW        = shell32.NewProc("ShellExecuteW")
	pGetOpenFileNameW     = comdlg32.NewProc("GetOpenFileNameW")
	pDwmSetWindowAttr     = dwmapi.NewProc("DwmSetWindowAttribute")
	pMciSendStringW       = winmm.NewProc("mciSendStringW")
	pInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")
)

type initCommonControls struct {
	size uint32
	icc  uint32
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type rect struct {
	left, top, right, bottom int32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type scrollInfo struct {
	cbSize    uint32
	fMask     uint32
	nMin      int32
	nMax      int32
	nPage     uint32
	nPos      int32
	nTrackPos int32
}

type drawItemStruct struct {
	ctlType    uint32
	ctlID      uint32
	itemID     uint32
	itemAction uint32
	itemState  uint32
	hwndItem   uintptr
	hDC        uintptr
	rcItem     rect
	itemData   uintptr
}

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

type winMsg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	ptX, ptY int32
	lPrivate uint32
}

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func rgb(r, g, b byte) uintptr {
	return uintptr(uint32(r) | uint32(g)<<8 | uint32(b)<<16)
}

func setDarkTitleBar(hwnd uintptr) {
	val := int32(1)
	pDwmSetWindowAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&val)), 4)
}

func createUIFont(size int32, bold bool) uintptr {
	weight := int32(400)
	if bold {
		weight = 700
	}
	h, _, _ := pCreateFontW.Call(
		uintptr(size), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(u16("Segoe UI"))),
	)
	return h
}

func openURL(url string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(url))), 0, 0, swShow)
}

func mciSend(cmd string) error {
	result, _, _ := pMciSendStringW.Call(uintptr(unsafe.Pointer(u16(cmd))), 0, 0, 0)
	if result != 0 {
		return fmt.Errorf("MCI command failed with code %d", result)
	}
	return nil
}

func readDrawItem(lParam uintptr) *drawItemStruct {
	if lParam == 0 {
		return nil
	}
	var dis drawItemStruct
	pRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dis)), lParam, unsafe.Sizeof(dis))
	return &dis
}
