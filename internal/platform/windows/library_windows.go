//go:build windows

package windows

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func OpenLibrary() (*library.Library, *os.File, error) {
	root := os.Getenv("LOCALAPPDATA")
	if root == "" {
		cfg, err := os.UserConfigDir()
		if err != nil {
			return nil, nil, err
		}
		root = cfg
	}
	dir := filepath.Join(root, "LiveEngine", "Soundboard")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	lockPath := filepath.Join(dir, ".lock")
	name, err := syscall.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, nil, err
	}
	// The handle keeps the catalog exclusive until the library closes.
	handle, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, nil, errors.Join(i18n.Msg("error_library_lock"), err)
	}
	lock := os.NewFile(uintptr(handle), lockPath)
	lib, err := library.Open(dir)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return lib, lock, nil
}
