//go:build unix

package main

import (
	"os"
	"os/signal"
	"syscall"
	"time"
)

// endSignals end hp as Ctrl+C does, and then by the signal itself, so that a shell
// or a supervisor sees it. SIGQUIT (Ctrl-\) is for a stack trace: no summary. One
// that was ignored at the start stays so: nohup does that with SIGHUP.
func endSignals() (sigs []os.Signal) {
	for _, s := range []os.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		if !signal.Ignored(s) {
			sigs = append(sigs, s)
		}
	}
	return sigs
}

// endBy ends hp by sig, which was one of endSignals. The terminal is given back
// before.
func endBy(sig os.Signal) {
	s := sig.(syscall.Signal)
	signal.Reset(s)
	_ = syscall.Kill(syscall.Getpid(), s)
	time.Sleep(patience) // the signal can come to another thread
	os.Exit(128 + int(s))
}
