//go:build linux && cgo

package input

/*
#cgo pkg-config: x11 xi
#include <X11/Xlib.h>
#include <X11/XKBlib.h>
#include <X11/extensions/XInput2.h>
#include <X11/keysym.h>
#include <poll.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

typedef struct {
    Display *dpy;
    int xi_opcode;
    int wake_read;
    int wake_write;
} XInputState;

static XInputState *xinput_open(void) {
    Display *dpy = XOpenDisplay(NULL);
    if (!dpy) return NULL;
    int opcode, event, error;
    if (!XQueryExtension(dpy, "XInputExtension", &opcode, &event, &error)) {
        XCloseDisplay(dpy);
        return NULL;
    }
    int major = 2, minor = 0;
    if (XIQueryVersion(dpy, &major, &minor) != Success || major < 2) {
        XCloseDisplay(dpy);
        return NULL;
    }
    unsigned char mask_bytes[XIMaskLen(XI_RawKeyRelease)] = {0};
    XISetMask(mask_bytes, XI_RawKeyPress);
    XISetMask(mask_bytes, XI_RawKeyRelease);
    XIEventMask mask;
    mask.deviceid = XIAllMasterDevices;
    mask.mask_len = sizeof(mask_bytes);
    mask.mask = mask_bytes;
    XISelectEvents(dpy, DefaultRootWindow(dpy), &mask, 1);
    XSync(dpy, False);

    int fds[2];
    if (pipe(fds) != 0) {
        XCloseDisplay(dpy);
        return NULL;
    }
    XInputState *st = calloc(1, sizeof(XInputState));
    st->dpy = dpy;
    st->xi_opcode = opcode;
    st->wake_read = fds[0];
    st->wake_write = fds[1];
    return st;
}

static void xinput_wake(XInputState *st) {
    if (!st) return;
    char c = 1;
    ssize_t unused = write(st->wake_write, &c, 1);
    (void)unused;
}

static void xinput_close(XInputState *st) {
    if (!st) return;
    close(st->wake_read);
    close(st->wake_write);
    XCloseDisplay(st->dpy);
    free(st);
}

// Returns 1 on key event, 0 on wake/exit, -1 on error.
static int xinput_next(XInputState *st, uint32_t *out_keysym, int *out_pressed, int *out_repeat) {
    for (;;) {
        while (XPending(st->dpy) > 0) {
            XEvent ev;
            XNextEvent(st->dpy, &ev);
            if (ev.xcookie.type == GenericEvent && ev.xcookie.extension == st->xi_opcode &&
                XGetEventData(st->dpy, &ev.xcookie)) {
                int evtype = ev.xcookie.evtype;
                if (evtype == XI_RawKeyPress || evtype == XI_RawKeyRelease) {
                    XIRawEvent *raw = (XIRawEvent *)ev.xcookie.data;
                    KeySym sym = XkbKeycodeToKeysym(st->dpy, (KeyCode)raw->detail, 0, 0);
                    int repeat = (evtype == XI_RawKeyPress) && ((raw->flags & XIKeyRepeat) != 0);
                    XFreeEventData(st->dpy, &ev.xcookie);
                    *out_keysym = (uint32_t)sym;
                    *out_pressed = (evtype == XI_RawKeyPress);
                    *out_repeat = repeat;
                    return 1;
                }
                XFreeEventData(st->dpy, &ev.xcookie);
            }
        }
        struct pollfd fds[2];
        fds[0].fd = ConnectionNumber(st->dpy);
        fds[0].events = POLLIN;
        fds[1].fd = st->wake_read;
        fds[1].events = POLLIN;
        if (poll(fds, 2, -1) < 0) return -1;
        if (fds[1].revents & POLLIN) return 0;
    }
}
*/
import "C"

import (
	"context"
	"fmt"
	"strings"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
)

// XInputBackend listens passively to X11 XI_RawKeyPress/Release without grabbing keys.
type XInputBackend struct{}

func NewXInputBackend() *XInputBackend {
	return &XInputBackend{}
}

func (b *XInputBackend) Name() string { return "xinput2" }

func (b *XInputBackend) SyncShortcuts(_ []ShortcutBinding) error { return nil }

func (b *XInputBackend) Start(ctx context.Context, onEvent func(KeyEvent)) error {
	st := C.xinput_open()
	if st == nil {
		return i18n.Msg("error_xinput")
	}
	defer C.xinput_close(st)

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			C.xinput_wake(st)
		case <-done:
		}
	}()
	defer close(done)

	var ctrl, alt, shift, sup bool
	for {
		var sym C.uint32_t
		var pressed, repeat C.int
		r := C.xinput_next(st, &sym, &pressed, &repeat)
		if r <= 0 {
			return nil
		}
		isDown := pressed != 0
		switch uint32(sym) {
		case 0xffe3, 0xffe4: // Control_L, Control_R
			ctrl = isDown
			continue
		case 0xffe9, 0xffea: // Alt_L, Alt_R
			alt = isDown
			continue
		case 0xffe1, 0xffe2: // Shift_L, Shift_R
			shift = isDown
			continue
		case 0xffeb, 0xffec: // Super_L, Super_R
			sup = isDown
			continue
		}
		if !isDown || repeat != 0 {
			continue
		}
		base := x11KeyName(uint32(sym))
		if base == "" {
			continue
		}
		var parts []string
		if ctrl {
			parts = append(parts, "ctrl")
		}
		if alt {
			parts = append(parts, "alt")
		}
		if shift {
			parts = append(parts, "shift")
		}
		if sup {
			parts = append(parts, "super")
		}
		parts = append(parts, base)
		onEvent(KeyEvent{
			Shortcut: strings.Join(parts, "+"),
			Pressed:  true,
			Repeat:   false,
			Backend:  "xinput2",
		})
	}
}

func x11KeyName(sym uint32) string {
	switch {
	case sym >= 'a' && sym <= 'z':
		return string(rune(sym))
	case sym >= 'A' && sym <= 'Z':
		return string(rune(sym - 'A' + 'a'))
	case sym >= '0' && sym <= '9':
		return string(rune(sym))
	case sym >= 0xffbe && sym <= 0xffc9: // F1..F12
		return fmt.Sprintf("f%d", sym-0xffbe+1)
	case sym >= 0xffb0 && sym <= 0xffb9: // KP_0..KP_9
		return fmt.Sprintf("kp_%d", sym-0xffb0)
	}
	switch sym {
	case 0x0020:
		return "space"
	case 0xff09:
		return "tab"
	case 0xff63:
		return "insert"
	case 0xffff:
		return "delete"
	case 0xff50:
		return "home"
	case 0xff57:
		return "end"
	case 0xff55:
		return "pageup"
	case 0xff56:
		return "pagedown"
	case 0xff52:
		return "up"
	case 0xff54:
		return "down"
	case 0xff51:
		return "left"
	case 0xff53:
		return "right"
	case 0xff8d:
		return "kp_enter"
	case 0xffab:
		return "kp_add"
	case 0xffad:
		return "kp_sub"
	case 0xffaa:
		return "kp_mul"
	case 0xffaf:
		return "kp_div"
	case 0xffae:
		return "kp_dec"
	case '-', '=', '[', ']', ';', '\'', ',', '.', '/', '\\', '`':
		return string(rune(sym))
	}
	return ""
}
