//go:build linux

package input

import (
	"os"
	"strings"
)

func AvailableBackends() []BackendInfo {
	return []BackendInfo{
		{ID: "auto", LabelKey: "backend_auto"},
		{ID: "portal", LabelKey: "backend_portal"},
		{ID: "xinput2", LabelKey: "backend_xinput2"},
		{ID: "evdev", LabelKey: "backend_evdev"},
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
