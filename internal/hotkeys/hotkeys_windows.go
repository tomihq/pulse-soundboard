package hotkeys

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	Alt      = 0x0001
	Control  = 0x0002
	noRepeat = 0x4000
	F9       = 0x78
	F10      = 0x79
	F11      = 0x7a

	wmQuit   = 0x0012
	wmHotKey = 0x0312
)

var (
	user32                = syscall.NewLazyDLL("user32.dll")
	kernel32              = syscall.NewLazyDLL("kernel32.dll")
	registerHotKey        = user32.NewProc("RegisterHotKey")
	unregisterHotKey      = user32.NewProc("UnregisterHotKey")
	peekMessageW          = user32.NewProc("PeekMessageW")
	getMessageW           = user32.NewProc("GetMessageW")
	translateMessage      = user32.NewProc("TranslateMessage")
	dispatchMessageW      = user32.NewProc("DispatchMessageW")
	postThreadMessageW    = user32.NewProc("PostThreadMessageW")
	getCurrentThreadID    = kernel32.NewProc("GetCurrentThreadId")
	setConsoleCtrlHandler = kernel32.NewProc("SetConsoleCtrlHandler")
)

type message struct {
	window  uintptr
	kind    uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
	private uint32
}

// NewQueue must be called on the locked thread that will run Loop.
func NewQueue() uint32 {
	var msg message
	peekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
	threadID, _, _ := getCurrentThreadID.Call()
	return uint32(threadID)
}

func Register(id, modifiers, key uintptr) error {
	result, _, err := registerHotKey.Call(0, id, modifiers|noRepeat, key)
	if result == 0 {
		return fmt.Errorf("shortcut unavailable (RegisterHotKey): %w", err)
	}
	return nil
}

func Unregister(id uintptr) {
	unregisterHotKey.Call(0, id)
}

func Loop(handleHotKey func(uintptr) error) error {
	var msg message
	for {
		result, _, err := getMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(result) {
		case -1:
			return fmt.Errorf("GetMessageW: %w", err)
		case 0:
			return nil
		}
		if msg.kind == wmHotKey {
			if err := handleHotKey(msg.wParam); err != nil {
				return err
			}
			continue
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		dispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func Quit(threadID uint32) bool {
	result, _, _ := postThreadMessageW.Call(uintptr(threadID), wmQuit, 0, 0)
	return result != 0
}

// QuitOnInterrupt delivers Ctrl+C and Ctrl+Break to the message loop.
func QuitOnInterrupt(threadID uint32) (func(), error) {
	callback := syscall.NewCallback(func(kind uint32) uintptr {
		if kind <= 1 && Quit(threadID) {
			return 1
		}
		return 0
	})
	result, _, err := setConsoleCtrlHandler.Call(callback, 1)
	if result == 0 {
		return nil, fmt.Errorf("SetConsoleCtrlHandler: %w", err)
	}
	return func() { setConsoleCtrlHandler.Call(callback, 0) }, nil
}
