//go:build windows

package windows

import (
	"os"
	"path/filepath"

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
	lock, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, nil, err
	}
	lib, err := library.Open(dir)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	return lib, lock, nil
}
