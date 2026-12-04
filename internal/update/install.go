package update

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const maxExecutableSize = 128 << 20

type Target struct {
	Executable string
	Package    Package
}

func InstalledTarget() Target {
	executable, err := os.Executable()
	if err != nil || runtime.GOARCH != "amd64" {
		return Target{}
	}
	target := Target{Executable: executable}
	switch runtime.GOOS {
	case "windows":
		target.Package = WindowsPortable
	case "linux":
		target.Package = UbuntuPortable
		if executable == "/usr/bin/pulse-soundboard" {
			target.Package = UbuntuDeb
		}
	}
	return target
}

func (t Target) Eligible(installed string, release Release) bool {
	current := versionPattern.FindStringSubmatch(installed)
	return current != nil && validRelease(release) &&
		packageVersion(release.Tag, release.Asset, t.Package) == release.Version &&
		compareVersions(versionPattern.FindStringSubmatch(release.Version), current) > 0
}

func (t Target) Restart() error {
	process := exec.Command(t.Executable)
	if err := process.Start(); err != nil {
		return err
	}
	return process.Process.Release()
}

func replaceExecutable(target string, contents io.Reader) error {
	file, err := os.CreateTemp(filepath.Dir(target), ".pulse-update-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	size, copyErr := io.Copy(file, io.LimitReader(contents, maxExecutableSize+1))
	modeErr := file.Chmod(0755)
	syncErr := file.Sync()
	if err := errors.Join(copyErr, modeErr, syncErr, file.Close()); err != nil {
		return err
	}
	if size == 0 || size > maxExecutableSize {
		return errors.New("invalid update executable size")
	}
	return os.Rename(file.Name(), target)
}

func installZip(path, target string) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()
	for _, entry := range archive.File {
		if entry.Name != "Pulse-Soundboard.exe" || !entry.Mode().IsRegular() {
			continue
		}
		file, err := entry.Open()
		if err != nil {
			return err
		}
		defer file.Close()
		return replaceExecutable(target, file)
	}
	return fmt.Errorf("Pulse-Soundboard.exe is missing from the update package")
}

func installTar(path, target string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer compressed.Close()
	reader := tar.NewReader(io.LimitReader(compressed, 2*maxExecutableSize))
	for {
		entry, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return errors.New("pulse-soundboard is missing from the update package")
		}
		if err != nil {
			return err
		}
		if entry.Name == "pulse-soundboard" && entry.Typeflag == tar.TypeReg {
			return replaceExecutable(target, reader)
		}
	}
}
