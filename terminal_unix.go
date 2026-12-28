//go:build unix

package main

import (
	"syscall"
	"unsafe"
)

// terminalWidth returns the columns of the terminal on stdout, which may be 0.
// ok is false when stdout is not a terminal.
func terminalWidth() (cols int, ok bool) {
	type winsize struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL,
		uintptr(syscall.Stdout),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)))
	return int(ws.Col), errno == 0
}

// enableEscapeCodes has nothing to do here: every terminal acts on them.
func enableEscapeCodes() (restore func(), ok bool) { return func() {}, true }
