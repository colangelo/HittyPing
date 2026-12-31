//go:build darwin

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// disableInputProcessing puts the terminal into a mode where keypresses
// don't affect the display. Disables echo, canonical mode, and extended
// input processing (VDISCARD, VREPRINT) while keeping signal generation
// (Ctrl+C) enabled. Returns a function to restore the original state; with
// dropKeys it throws away what was typed so far, so that no shell gets it.
func disableInputProcessing() (restore func(dropKeys bool)) {
	fd := int(os.Stdin.Fd())
	termios, err := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if err != nil {
		return func(bool) {}
	}
	old := *termios
	// ECHO: don't echo keypresses
	// ICANON: disable canonical mode (line buffering, control char processing)
	// IEXTEN: disable extended input processing (VDISCARD=Ctrl-O, VREPRINT=Ctrl-R)
	// Keep ISIG enabled so Ctrl+C still generates SIGINT
	termios.Lflag &^= unix.ECHO | unix.ICANON | unix.IEXTEN
	// NOFLSH: or Ctrl+C and Ctrl-Z throw away output that is not shown yet (and
	// what was typed, which is why restore can do that)
	termios.Lflag |= unix.NOFLSH
	if err := unix.IoctlSetTermios(fd, unix.TIOCSETA, termios); err != nil {
		return func(bool) {}
	}
	return func(dropKeys bool) {
		if dropKeys {
			_ = unix.IoctlSetPointerInt(fd, unix.TIOCFLUSH, unix.TCIFLUSH)
		}
		_ = unix.IoctlSetTermios(fd, unix.TIOCSETA, &old)
	}
}
