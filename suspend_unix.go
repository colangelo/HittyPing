//go:build unix

package main

import (
	"os"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// jobControlSignals are Ctrl-Z and the shell's fg.
var jobControlSignals = []os.Signal{syscall.SIGTSTP, syscall.SIGCONT}

func isSuspend(s os.Signal) bool { return s == syscall.SIGTSTP }

// canSuspend reports whether a shell with job control started hp. When hp is in
// the session's own process group (ssh -t host hp, docker run -it, a terminal
// that runs hp directly) nobody could resume it, and the kernel ignores the
// default Ctrl-Z there too.
func canSuspend() bool {
	sid, err := unix.Getsid(0)
	return err == nil && sid != unix.Getpgrp()
}

// suspend stops the process and returns when it runs again. It sends SIGSTOP:
// after signal.Notify the Go runtime keeps its own SIGTSTP handler, also after
// signal.Reset, so a second SIGTSTP would not stop anything.
func suspend(ch <-chan os.Signal) (interrupted bool) {
	if err := syscall.Kill(syscall.Getpid(), syscall.SIGSTOP); err != nil {
		return false
	}
	var resumed <-chan time.Time
	for {
		select {
		case <-resumed:
			return false
		case s := <-ch:
			switch {
			case s == os.Interrupt:
				return true
			case s == syscall.SIGCONT:
				// The kill of a shell sends SIGTERM and then this one, and here
				// they can come in the other order.
				resumed = time.After(20 * time.Millisecond)
			case slices.Contains(endSignals(), s):
				endBy(s) // without a word: the terminal is the shell's
			}
		}
	}
}
