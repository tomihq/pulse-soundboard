//go:build linux

package input

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

const (
	evKey = 0x01
)

// EvdevBackend reads Linux /dev/input/event* keyboard devices passively (without EVIOCGRAB),
// so keystrokes continue reaching the active game/application.
type EvdevBackend struct{}

func NewEvdevBackend() *EvdevBackend {
	return &EvdevBackend{}
}

func (b *EvdevBackend) Name() string { return "evdev" }

func (b *EvdevBackend) SyncShortcuts(_ []ShortcutBinding) error { return nil }

func (b *EvdevBackend) Start(ctx context.Context, onEvent func(KeyEvent)) error {
	paths, err := filepath.Glob("/dev/input/event*")
	if err != nil || len(paths) == 0 {
		return errors.New("no se encontraron dispositivos en /dev/input/event*")
	}

	var files []*os.File
	var permErr error
	for _, p := range paths {
		f, err := os.OpenFile(p, os.O_RDONLY, 0)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				permErr = err
			}
			continue
		}
		if !isKeyboardDevice(f) {
			f.Close()
			continue
		}
		files = append(files, f)
	}

	if len(files) == 0 {
		if permErr != nil {
			return errors.New("sin permisos en /dev/input/event* (agregá tu usuario al grupo 'input' o usá Portal/X11)")
		}
		return errors.New("no se encontraron teclados legibles en /dev/input/event*")
	}

	// Close all FDs when ctx is cancelled to unblock blocking reads cleanly.
	go func() {
		<-ctx.Done()
		for _, f := range files {
			f.Close()
		}
	}()

	var wg sync.WaitGroup
	var modMu sync.Mutex
	var mods struct {
		lctrl, rctrl   bool
		lalt, ralt     bool
		lshift, rshift bool
		lmeta, rmeta   bool
	}

	for _, f := range files {
		wg.Add(1)
		go func(dev *os.File) {
			defer wg.Done()
			// input_event on 64-bit Linux is 24 bytes: sec(8) + usec(8) + type(2) + code(2) + value(4).
			buf := make([]byte, 24)
			for {
				n, err := dev.Read(buf)
				if err != nil || n < 24 {
					return
				}
				typ := binary.LittleEndian.Uint16(buf[16:18])
				if typ != evKey {
					continue
				}
				code := binary.LittleEndian.Uint16(buf[18:20])
				val := int32(binary.LittleEndian.Uint32(buf[20:24]))
				// val: 0 = release, 1 = press, 2 = autorepeat
				if val == 2 {
					continue
				}
				pressed := val == 1

				modMu.Lock()
				isMod := true
				switch code {
				case 29:
					mods.lctrl = pressed
				case 97:
					mods.rctrl = pressed
				case 56:
					mods.lalt = pressed
				case 100:
					mods.ralt = pressed
				case 42:
					mods.lshift = pressed
				case 54:
					mods.rshift = pressed
				case 125:
					mods.lmeta = pressed
				case 126:
					mods.rmeta = pressed
				default:
					isMod = false
				}
				if isMod || !pressed {
					modMu.Unlock()
					continue
				}
				base := evdevKeyName(code)
				if base == "" {
					modMu.Unlock()
					continue
				}
				var parts []string
				if mods.lctrl || mods.rctrl {
					parts = append(parts, "ctrl")
				}
				if mods.lalt || mods.ralt {
					parts = append(parts, "alt")
				}
				if mods.lshift || mods.rshift {
					parts = append(parts, "shift")
				}
				if mods.lmeta || mods.rmeta {
					parts = append(parts, "super")
				}
				modMu.Unlock()

				parts = append(parts, base)
				onEvent(KeyEvent{
					Shortcut: strings.Join(parts, "+"),
					Pressed:  true,
					Repeat:   false,
					Backend:  "evdev",
				})
			}
		}(f)
	}

	<-ctx.Done()
	wg.Wait()
	return nil
}

func isKeyboardDevice(f *os.File) bool {
	// EVIOCGBIT(EV_KEY=1, len=16) -> 0x80104521 on Linux x86_64/arm64.
	var keybits [16]byte
	const eviocgbitKey = 0x80104521
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), eviocgbitKey, uintptr(unsafe.Pointer(&keybits[0])))
	if errno != 0 {
		return false
	}
	// Check if KEY_A (30) and KEY_ENTER (28) bits are set -> real keyboard.
	hasA := (keybits[30/8] & (1 << (30 % 8))) != 0
	hasEnter := (keybits[28/8] & (1 << (28 % 8))) != 0
	return hasA && hasEnter
}

func evdevKeyName(code uint16) string {
	switch code {
	case 2:
		return "1"
	case 3:
		return "2"
	case 4:
		return "3"
	case 5:
		return "4"
	case 6:
		return "5"
	case 7:
		return "6"
	case 8:
		return "7"
	case 9:
		return "8"
	case 10:
		return "9"
	case 11:
		return "0"
	case 12:
		return "-"
	case 13:
		return "="
	case 15:
		return "tab"
	case 16:
		return "q"
	case 17:
		return "w"
	case 18:
		return "e"
	case 19:
		return "r"
	case 20:
		return "t"
	case 21:
		return "y"
	case 22:
		return "u"
	case 23:
		return "i"
	case 24:
		return "o"
	case 25:
		return "p"
	case 26:
		return "["
	case 27:
		return "]"
	case 30:
		return "a"
	case 31:
		return "s"
	case 32:
		return "d"
	case 33:
		return "f"
	case 34:
		return "g"
	case 35:
		return "h"
	case 36:
		return "j"
	case 37:
		return "k"
	case 38:
		return "l"
	case 39:
		return ";"
	case 40:
		return "'"
	case 41:
		return "`"
	case 43:
		return "\\"
	case 44:
		return "z"
	case 45:
		return "x"
	case 46:
		return "c"
	case 47:
		return "v"
	case 48:
		return "b"
	case 49:
		return "n"
	case 50:
		return "m"
	case 51:
		return ","
	case 52:
		return "."
	case 53:
		return "/"
	case 57:
		return "space"
	case 59, 60, 61, 62, 63, 64, 65, 66, 67, 68:
		return fmt.Sprintf("f%d", code-59+1)
	case 87:
		return "f11"
	case 88:
		return "f12"
	case 71:
		return "kp_7"
	case 72:
		return "kp_8"
	case 73:
		return "kp_9"
	case 74:
		return "kp_sub"
	case 75:
		return "kp_4"
	case 76:
		return "kp_5"
	case 77:
		return "kp_6"
	case 78:
		return "kp_add"
	case 79:
		return "kp_1"
	case 80:
		return "kp_2"
	case 81:
		return "kp_3"
	case 82:
		return "kp_0"
	case 83:
		return "kp_dec"
	case 96:
		return "kp_enter"
	case 98:
		return "kp_div"
	case 55:
		return "kp_mul"
	case 102:
		return "home"
	case 103:
		return "up"
	case 104:
		return "pageup"
	case 105:
		return "left"
	case 106:
		return "right"
	case 107:
		return "end"
	case 108:
		return "down"
	case 109:
		return "pagedown"
	case 110:
		return "insert"
	case 111:
		return "delete"
	}
	return ""
}
