package windows

import (
	"errors"
	"syscall"
	"testing"
)

func TestOpenLibraryHoldsExclusiveCatalogLock(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	_, lock, err := OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = lock.Close() })
	_, second, err := OpenLibrary()
	if second != nil {
		_ = second.Close()
	}
	const sharingViolation = syscall.Errno(32)
	if !errors.Is(err, sharingViolation) {
		t.Fatalf("opening the same catalog twice: got %v, want sharing violation", err)
	}
	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	_, reopened, err := OpenLibrary()
	if err != nil {
		t.Fatal(err)
	}
	_ = reopened.Close()
}
