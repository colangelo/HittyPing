//go:build unix

package main

import (
	"os"
	"syscall"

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
	for s := range ch {
		if s == os.Interrupt {
			return true
		}
		if s == syscall.SIGCONT {
			return false
		}
	}
	return false
}
