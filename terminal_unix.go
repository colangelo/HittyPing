//go:build unix

package main

import (
	"syscall"
	"unsafe"
)

// terminalSize returns the size of the terminal on stdout, which may be 0.
// ok is false when stdout is not a terminal.
func terminalSize() (size windowSize, ok bool) {
	type winsize struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL,
		uintptr(syscall.Stdout),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)))
	return windowSize{int(ws.Col), int(ws.Row)}, errno == 0
}

// enableEscapeCodes has nothing to do here: every terminal acts on them.
func enableEscapeCodes() (restore func(), ok bool) { return func() {}, true }
