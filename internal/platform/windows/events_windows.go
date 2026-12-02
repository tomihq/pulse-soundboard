package windows

import (
	"fmt"
	"syscall"
	"unsafe"
)

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	createEventW    = kernel32.NewProc("CreateEventW")
	setEvent        = kernel32.NewProc("SetEvent")
	resetEvent      = kernel32.NewProc("ResetEvent")
	waitForMultiple = kernel32.NewProc("WaitForMultipleObjects")
)

func NewEvent() (syscall.Handle, error) {
	handle, _, err := createEventW.Call(0, 0, 0, 0) // auto-reset, initially unsignaled
	if handle == 0 {
		return 0, fmt.Errorf("CreateEventW: %w", err)
	}
	return syscall.Handle(handle), nil
}

func Signal(event syscall.Handle) error {
	result, _, err := setEvent.Call(uintptr(event))
	if result == 0 {
		return fmt.Errorf("SetEvent: %w", err)
	}
	return nil
}

func Reset(event syscall.Handle) error {
	result, _, err := resetEvent.Call(uintptr(event))
	if result == 0 {
		return fmt.Errorf("ResetEvent: %w", err)
	}
	return nil
}

// Wait blocks indefinitely and returns the index of the signaled event.
func Wait(events []syscall.Handle) (int, error) {
	result, _, err := syscall.SyscallN(waitForMultiple.Addr(),
		uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), 0, 0xffffffff,
	)
	if result < uintptr(len(events)) {
		return int(result), nil
	}
	return 0, fmt.Errorf("WaitForMultipleObjects returned %#x: %w", result, err)
}
