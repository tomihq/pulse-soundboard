// Package input provides event-driven, non-blocking global keyboard listeners
// across Windows and Linux without stealing keystrokes from focused applications.
package input

import "context"

// KeyEvent represents a normalized global key press.
type KeyEvent struct {
	Shortcut string
	Pressed  bool
	Repeat   bool
	Backend  string
}

// ShortcutBinding describes a shortcut to register with portal-based backends.
type ShortcutBinding struct {
	ID          string
	Shortcut    string
	Description string
}

// Backend is a platform-specific global keyboard listener.
type Backend interface {
	Name() string
	Start(ctx context.Context, onEvent func(KeyEvent)) error
	SyncShortcuts(bindings []ShortcutBinding) error
}

// BackendInfo describes an available backend for Settings UI display.
type BackendInfo struct {
	ID       string
	LabelKey string
}
