//go:build windows

package main

import "os"

// disableInputProcessing is a no-op on Windows; the console does not
// process input control characters in the same way Unix terminals do.
func disableInputProcessing() (restore func(dropKeys bool)) {
	return func(bool) {}
}

// jobControlSignals is empty on Windows (no Ctrl-Z, no fg).
var jobControlSignals []os.Signal

func isSuspend(os.Signal) bool { return false }

func canSuspend() bool { return false }

func suspend(<-chan os.Signal) (interrupted bool) { return false }
