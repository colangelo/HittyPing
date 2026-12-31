//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// terminalSize returns the size of the console window on stdout. ok is false when
// stdout is not a console.
func terminalSize() (size windowSize, ok bool) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(os.Stdout.Fd()), &info); err != nil {
		return windowSize{}, false
	}
	w := info.Window
	return windowSize{int(w.Right-w.Left) + 1, int(w.Bottom-w.Top) + 1}, true
}

// enableEscapeCodes makes the console on stdout act on colors and cursor codes.
// It does not do so by itself for every program. ok is false on a Windows that
// cannot (before Windows 10).
func enableEscapeCodes() (restore func(), ok bool) {
	console := windows.Handle(os.Stdout.Fd())
	var before uint32
	if err := windows.GetConsoleMode(console, &before); err != nil {
		return func() {}, false
	}
	mode := before | windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if err := windows.SetConsoleMode(console, mode); err != nil {
		return func() {}, false
	}
	return func() { _ = windows.SetConsoleMode(console, before) }, true
}
