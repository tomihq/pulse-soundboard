package linux

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/tomihq/live-engine-soundboard/internal/i18n"
	"github.com/tomihq/live-engine-soundboard/internal/library"
)

func OpenLibrary() (*library.Library, *os.File, error) {
	root := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(root) {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil, err
		}
		root = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(root, "live-engine", "soundboard")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, nil, i18n.Msg("error_library_in_use")
		}
		return nil, nil, errors.Join(i18n.Msg("error_library_lock"), err)
	}
	lib, err := library.Open(dir)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return lib, lock, nil
}
