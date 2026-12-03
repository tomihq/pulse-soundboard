//go:build windows

package input

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const (
	wmDestroy     = 0x0002
	wmQuit        = 0x0012
	wmInput       = 0x00FF
	hwndMessage   = ^uintptr(2) // HWND_MESSAGE = (HWND)-3
	ridInput      = 0x10000003
	rimTypeKbd    = 1
	riKeyBreak    = 0x0001
	ridevInputSnk = 0x00000100
)

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	registerClassExW     = user32.NewProc("RegisterClassExW")
	createWindowExW      = user32.NewProc("CreateWindowExW")
	destroyWindow        = user32.NewProc("DestroyWindow")
	defWindowProcW       = user32.NewProc("DefWindowProcW")
	registerRawInputDevs = user32.NewProc("RegisterRawInputDevices")
	getRawInputData      = user32.NewProc("GetRawInputData")
	getMessageW          = user32.NewProc("GetMessageW")
	dispatchMessageW     = user32.NewProc("DispatchMessageW")
	postMessageW         = user32.NewProc("PostMessageW")
	getKeyState          = user32.NewProc("GetKeyState")
	getModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
)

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

type rawInputDevice struct {
	usUsagePage uint16
	usUsage     uint16
	dwFlags     uint32
	hwndTarget  uintptr
}

type rawInputHeader struct {
	dwType  uint32
	dwSize  uint32
	hDevice uintptr
	wParam  uintptr
}

type rawKeyboard struct {
	makeCode         uint16
	flags            uint16
	reserved         uint16
	vKey             uint16
	message          uint32
	extraInformation uint32
}

type rawInput struct {
	header   rawInputHeader
	keyboard rawKeyboard
}

type msg struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	ptX      int32
	ptY      int32
	lPrivate uint32
}

// RawInputBackend listens to global keyboard events on Windows via RIDEV_INPUTSINK
// without consuming or blocking keystrokes from focused applications.
type RawInputBackend struct{}

func NewRawInputBackend() *RawInputBackend {
	return &RawInputBackend{}
}

func (b *RawInputBackend) Name() string { return "rawinput" }

func (b *RawInputBackend) SyncShortcuts(_ []ShortcutBinding) error { return nil }

func (b *RawInputBackend) Start(ctx context.Context, onEvent func(KeyEvent)) error {
	ready := make(chan error, 1)
	var hwndVal atomic.Uintptr

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		hInst, _, _ := getModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString("LiveEngineRawInputWnd")

		var down [256]bool
		wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
			switch uMsg {
			case wmInput:
				var size uint32
				headerSize := uint32(unsafe.Sizeof(rawInputHeader{}))
				getRawInputData.Call(lParam, ridInput, 0, uintptr(unsafe.Pointer(&size)), uintptr(headerSize))
				if size == 0 || size > 256 {
					return 0
				}
				buf := make([]byte, size)
				ret, _, _ := getRawInputData.Call(lParam, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), uintptr(headerSize))
				if int32(ret) <= 0 {
					return 0
				}
				ri := (*rawInput)(unsafe.Pointer(&buf[0]))
				if ri.header.dwType != rimTypeKbd {
					return 0
				}
				vk := ri.keyboard.vKey
				if vk >= 256 {
					return 0
				}
				isUp := (ri.keyboard.flags & riKeyBreak) != 0
				if isUp {
					down[vk] = false
					return 0
				}
				repeat := down[vk]
				down[vk] = true
				if repeat {
					return 0
				}
				if shortcut := formatWinVKey(vk, func(key uint16) bool { return down[key] }); shortcut != "" {
					onEvent(KeyEvent{
						Shortcut: shortcut,
						Pressed:  true,
						Repeat:   false,
						Backend:  "rawinput",
					})
				}
				return 0
			case wmDestroy:
				postMessageW.Call(hwnd, wmQuit, 0, 0)
				return 0
			}
			r, _, _ := defWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
			return r
		})

		wc := wndClassExW{
			cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			lpfnWndProc:   wndProc,
			hInstance:     hInst,
			lpszClassName: className,
		}
		registerClassExW.Call(uintptr(unsafe.Pointer(&wc)))

		hwnd, _, err := createWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, hInst, 0)
		if hwnd == 0 {
			ready <- fmt.Errorf("CreateWindowExW: %w", err)
			return
		}
		hwndVal.Store(hwnd)

		rid := rawInputDevice{
			usUsagePage: 0x01,
			usUsage:     0x06,
			dwFlags:     ridevInputSnk,
			hwndTarget:  hwnd,
		}
		ok, _, err := registerRawInputDevs.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid))
		if ok == 0 {
			destroyWindow.Call(hwnd)
			ready <- fmt.Errorf("RegisterRawInputDevices: %w", err)
			return
		}
		ready <- nil

		var m msg
		for {
			ret, _, _ := getMessageW.Call(uintptr(unsafe.Pointer(&m)), hwnd, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			dispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()

	if err := <-ready; err != nil {
		return err
	}
	<-ctx.Done()
	if hwnd := hwndVal.Load(); hwnd != 0 {
		postMessageW.Call(hwnd, wmDestroy, 0, 0)
	}
	return nil
}

// WindowShortcut translates a key event using the focused window's modifier state.
func WindowShortcut(vk uint16) string {
	return formatWinVKey(vk, func(key uint16) bool {
		state, _, _ := getKeyState.Call(uintptr(key))
		return uint16(state)&0x8000 != 0
	})
}

func formatWinVKey(vk uint16, down func(uint16) bool) string {
	// Skip pure modifier keys as standalone triggers.
	switch vk {
	case 0x10, 0x11, 0x12, 0x5B, 0x5C, 0xA0, 0xA1, 0xA2, 0xA3, 0xA4, 0xA5:
		return ""
	}
	base := winVKeyName(vk)
	if base == "" {
		return ""
	}
	var parts []string
	if down(0x11) || down(0xA2) || down(0xA3) {
		parts = append(parts, "ctrl")
	}
	if down(0x12) || down(0xA4) || down(0xA5) {
		parts = append(parts, "alt")
	}
	if down(0x10) || down(0xA0) || down(0xA1) {
		parts = append(parts, "shift")
	}
	if down(0x5B) || down(0x5C) {
		parts = append(parts, "super")
	}
	parts = append(parts, base)
	return strings.Join(parts, "+")
}

func winVKeyName(vk uint16) string {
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
