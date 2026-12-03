package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

func audioFileFilter() []uint16 {
	// Win32 expects a NUL after each label and pattern, plus a final NUL.
	return utf16.Encode([]rune("Audio (WAV, MP3, OGG)\x00*.wav;*.mp3;*.ogg\x00Todos\x00*.*\x00\x00"))
}

func selectAudioFiles(owner uintptr) ([]string, error) {
	files := make([]uint16, 32768)
	filter := audioFileFilter()
	dialog := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   owner,
		lpstrFilter: &filter[0],
		lpstrFile:   &files[0],
		nMaxFile:    uint32(len(files)),
		lpstrTitle:  u16("Importar audio"),
		flags:       ofnExplorer | ofnAllowMultiSel | ofnFileMustExist | ofnNoChangeDir,
	}
	ok, _, _ := pGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&dialog)))
	if ok == 0 {
		code, _, _ := pCommDlgExtendedError.Call()
		if code == 0 {
			return nil, nil // The user canceled the dialog.
		}
		return nil, fmt.Errorf("GetOpenFileNameW (%#x)", code)
	}
	return selectedPaths(files), nil
}

func selectedPaths(files []uint16) []string {
	var parts []string
	for {
		end := slices.Index(files, 0)
		if end <= 0 {
			break
		}
		parts = append(parts, syscall.UTF16ToString(files[:end]))
		files = files[end+1:]
	}
	if len(parts) <= 1 {
		return parts
	}
	dir, names := parts[0], parts[1:]
	for i, name := range names {
		names[i] = filepath.Join(dir, name)
	}
	return names
}

func droppedFiles(drop uintptr) []string {
	defer pDragFinish.Call(drop)
	count, _, _ := pDragQueryFileW.Call(drop, ^uintptr(0), 0, 0)
	paths := make([]string, count)
	for i := range paths {
		length, _, _ := pDragQueryFileW.Call(drop, uintptr(i), 0, 0)
		if length == 0 {
			continue
		}
		path := make([]uint16, length+1)
		if copied, _, _ := pDragQueryFileW.Call(drop, uintptr(i), uintptr(unsafe.Pointer(&path[0])), uintptr(len(path))); copied == length {
			paths[i] = syscall.UTF16ToString(path)
		}
	}
	return paths
}
