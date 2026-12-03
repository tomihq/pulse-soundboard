package windows

import (
	"fmt"
	"sync"
	"syscall"
	"unsafe"
)

const (
	mmMCINotify         = 0x03B9
	mciNotifySuccessful = 1
	mciNotifyFailure    = 8
)

var (
	mciUser32       = syscall.NewLazyDLL("user32.dll")
	mciKernel32     = syscall.NewLazyDLL("kernel32.dll")
	mciRegisterWnd  = mciUser32.NewProc("RegisterClassW")
	mciCreateWnd    = mciUser32.NewProc("CreateWindowExW")
	mciDestroyWnd   = mciUser32.NewProc("DestroyWindow")
	mciDefaultWnd   = mciUser32.NewProc("DefWindowProcW")
	mciGetModule    = mciKernel32.NewProc("GetModuleHandleW")
	mciClassName, _ = syscall.UTF16PtrFromString("PulseMCICompletion")
	mciRegister     sync.Once
	mciRegisterErr  error
	mciCallbacks    sync.Map
)

type mciWindowClass struct {
	style       uint32
	wndProc     uintptr
	classExtra  int32
	windowExtra int32
	instance    uintptr
	icon        uintptr
	cursor      uintptr
	background  uintptr
	menu        *uint16
	class       *uint16
}

// Every playback run receives its own window, so a queued notification from
// a closed device cannot be associated with a newer sound.
func newMCINotifier(done func(error)) (uintptr, error) {
	instance, _, _ := mciGetModule.Call(0)
	mciRegister.Do(func() {
		class := mciWindowClass{instance: instance, class: mciClassName, wndProc: syscall.NewCallback(mciWindowProc)}
		if atom, _, err := mciRegisterWnd.Call(uintptr(unsafe.Pointer(&class))); atom == 0 {
			mciRegisterErr = fmt.Errorf("register MCI completion window: %w", err)
		}
	})
	if mciRegisterErr != nil {
		return 0, mciRegisterErr
	}
	const messageOnlyWindow = ^uintptr(2)
	hwnd, _, err := mciCreateWnd.Call(0, uintptr(unsafe.Pointer(mciClassName)), 0, 0, 0, 0, 0, 0, messageOnlyWindow, 0, instance, 0)
	if hwnd == 0 {
		return 0, fmt.Errorf("create MCI completion window: %w", err)
	}
	mciCallbacks.Store(hwnd, done)
	return hwnd, nil
}

func destroyMCIWindow(hwnd uintptr) {
	mciCallbacks.Delete(hwnd)
	mciDestroyWnd.Call(hwnd)
}

func mciWindowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if msg == mmMCINotify {
		if callback, ok := mciCallbacks.Load(hwnd); ok {
			switch wParam {
			case mciNotifySuccessful:
				callback.(func(error))(nil)
			case mciNotifyFailure:
				callback.(func(error))(fmt.Errorf("MCI playback failed on device %d", lParam))
			}
		}
		return 0
	}
	ret, _, _ := mciDefaultWnd.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
