//go:build linux

package input

import (
	"os"
	"strings"
)

func AvailableBackends() []BackendInfo {
	return []BackendInfo{
		{ID: "auto", Label: "Automático (recomendado)"},
		{ID: "portal", Label: "Wayland — Global Shortcuts Portal"},
		{ID: "xinput2", Label: "X11 — XInput2 (escucha pasiva)"},
		{ID: "evdev", Label: "Direct input — evdev (/dev/input)"},
	}
}

func NewBackend(mode string) Backend {
	switch mode {
	case "portal":
		return NewPortalBackend()
	case "xinput2":
		return NewXInputBackend()
	case "evdev":
		return NewEvdevBackend()
	default:
		session := strings.ToLower(os.Getenv("XDG_SESSION_TYPE"))
		if session == "wayland" {
			return NewPortalBackend()
		}
		return NewXInputBackend()
	}
}
