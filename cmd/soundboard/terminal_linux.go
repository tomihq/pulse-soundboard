package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/tomihq/live-engine-soundboard/internal/library"
)

type terminalCommand struct {
	text string
	err  error
}

type terminalInput struct {
	file   *os.File
	mu     sync.Mutex
	saved  *syscall.Termios
	closed bool
}

func (t *terminalInput) read(ctx context.Context) <-chan terminalCommand {
	commands := make(chan terminalCommand)
	send := func(cmd terminalCommand) bool {
		select {
		case commands <- cmd:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() {
		reader := bufio.NewReader(t.file)
		for {
			line, err := reader.ReadString('\n')
			line = strings.TrimSpace(line)
			if strings.EqualFold(line, "keys") {
				if !t.readKeys(reader, send) {
					return
				}
			} else if line != "" && !send(terminalCommand{text: line}) {
				return
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					err = nil
				}
				send(terminalCommand{text: "quit", err: err})
				return
			}
		}
	}()
	return commands
}

func (t *terminalInput) readKeys(reader *bufio.Reader, send func(terminalCommand) bool) bool {
	if err := t.enableKeys(); err != nil {
		return send(terminalCommand{err: err})
	}
	if !send(terminalCommand{text: "keys"}) {
		return false
	}
	for {
		key, err := reader.ReadByte()
		if err != nil {
			if errors.Is(err, io.EOF) {
				err = nil
			}
			send(terminalCommand{text: "quit", err: err})
			return false
		}
		if key == '\n' || key == '\r' {
			t.mu.Lock()
			err := t.restoreKeys()
			t.mu.Unlock()
			return send(terminalCommand{text: "commands", err: err})
		}
		if text := strings.ToLower(string(key)); library.ValidKey(text) && !send(terminalCommand{text: text}) {
			return false
		}
	}
}

func (t *terminalInput) enableKeys() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return context.Canceled
	}
	if t.saved != nil {
		return nil
	}
	var old syscall.Termios
	if err := t.termios(syscall.TCGETS, &old); err != nil {
		if err == syscall.ENOTTY {
			return errors.New("key mode needs an interactive terminal. Enter a bound key followed by Enter")
		}
		return err
	}
	mode := old
	mode.Lflag &^= syscall.ICANON | syscall.ECHO
	mode.Cc[syscall.VMIN] = 1
	mode.Cc[syscall.VTIME] = 0
	if err := t.termios(syscall.TCSETS, &mode); err != nil {
		return err
	}
	t.saved = &old
	return nil
}

func (t *terminalInput) restoreKeys() error {
	if t.saved == nil {
		return nil
	}
	if err := t.termios(syscall.TCSETS, t.saved); err != nil {
		return err
	}
	t.saved = nil
	return nil
}

func (t *terminalInput) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = true
	return t.restoreKeys()
}

func (t *terminalInput) termios(request uintptr, mode *syscall.Termios) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, t.file.Fd(), request, uintptr(unsafe.Pointer(mode)))
	if errno != 0 {
		return errno
	}
	return nil
}
