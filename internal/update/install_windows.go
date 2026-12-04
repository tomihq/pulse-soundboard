package update

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/version"
)

const helperFlag = "--pulse-apply-update"

func (s *Store) installerLock(inherit bool) (syscall.Handle, error) {
	path, err := syscall.UTF16PtrFromString(filepath.Join(s.dir, "install.lock"))
	if err != nil {
		return 0, err
	}
	var attributes *syscall.SecurityAttributes
	if inherit {
		attributes = &syscall.SecurityAttributes{InheritHandle: 1}
		attributes.Length = uint32(unsafe.Sizeof(*attributes))
	}
	return syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, attributes, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
}

func (s *Store) InstallerRunning() bool {
	const sharingViolation = syscall.Errno(32)
	handle, err := s.installerLock(false)
	if err == nil {
		_ = syscall.CloseHandle(handle)
	}
	return errors.Is(err, sharingViolation)
}

func copyExecutable(source, target string) error {
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	return replaceExecutable(target, file)
}

func (s *Store) CleanupHelper() {
	_ = os.Remove(filepath.Join(s.dir, "installer.exe"))
}

func (s *Store) ScheduleWindows(target Target, restart bool) error {
	guard, err := s.installerLock(true)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(guard)
	helper := filepath.Join(s.dir, "installer.exe")
	if err := copyExecutable(target.Executable, helper); err != nil {
		return err
	}
	process, err := syscall.GetCurrentProcess()
	if err != nil {
		return err
	}
	var parent syscall.Handle
	if err := syscall.DuplicateHandle(process, process, process, &parent, syscall.SYNCHRONIZE, true, 0); err != nil {
		return err
	}
	defer syscall.CloseHandle(parent)
	cmd := exec.Command(helper, helperFlag, strconv.FormatUint(uint64(parent), 10), target.Executable, strconv.FormatBool(restart), strconv.FormatUint(uint64(guard), 10))
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{parent, guard}}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// RunWindowsHelper handles the private helper entry point before opening the desktop.
func RunWindowsHelper(args []string) bool {
	if len(args) < 2 || args[1] != helperFlag {
		return false
	}
	if len(args) != 6 {
		return true
	}
	self, err := os.Executable()
	if err != nil || filepath.Base(self) != "installer.exe" || filepath.Base(filepath.Dir(self)) != "updates" {
		return true
	}
	parent, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil {
		return true
	}
	guard, err := strconv.ParseUint(args[5], 10, 64)
	if err != nil {
		return true
	}
	releaseGuard := func() {
		if guard != 0 {
			_ = syscall.CloseHandle(syscall.Handle(guard))
			guard = 0
		}
	}
	defer releaseGuard()
	handle := syscall.Handle(parent)
	result, err := syscall.WaitForSingleObject(handle, syscall.INFINITE)
	syscall.CloseHandle(handle)
	if err != nil || result != syscall.WAIT_OBJECT_0 {
		return true
	}
	store, err := Open(filepath.Dir(filepath.Dir(self)))
	if err != nil {
		return true
	}
	target := Target{Executable: args[3], Package: WindowsPortable}
	if err := store.installWindows(target, args[4] == "true", releaseGuard); err != nil {
		_ = store.RecordInstallFailure()
		if args[4] == "true" {
			releaseGuard()
			_ = target.Restart()
		}
	}
	return true
}

func (s *Store) installWindows(target Target, restart bool, releaseGuard func()) error {
	path, release, err := s.Pending()
	if err != nil {
		return err
	}
	if release == nil || !target.Eligible(version.Version, *release) {
		return errors.New("no eligible pending update")
	}
	backup, err := os.CreateTemp(filepath.Dir(target.Executable), ".pulse-backup-")
	if err != nil {
		return err
	}
	backupPath := backup.Name()
	if err := backup.Close(); err != nil {
		return err
	}
	defer func() {
		if backupPath != "" {
			_ = os.Remove(backupPath)
		}
	}()
	source, err := os.Open(target.Executable)
	if err != nil {
		return err
	}
	destination, err := os.OpenFile(backupPath, os.O_WRONLY, 0600)
	if err != nil {
		source.Close()
		return err
	}
	_, copyErr := io.Copy(destination, source)
	if err := errors.Join(copyErr, source.Close(), destination.Sync(), destination.Close()); err != nil {
		return err
	}
	if err := installZip(path, target.Executable); err != nil {
		return err
	}
	if restart {
		releaseGuard()
		if err := target.Restart(); err != nil {
			if rollback := os.Rename(backupPath, target.Executable); rollback != nil {
				// Keep the previous executable available if it cannot be restored.
				backupPath = ""
				return errors.Join(err, rollback)
			}
			return err
		}
	}
	_ = s.Clear()
	return nil
}
