package main

import (
	"fmt"
	"sync"
)

type windowSize struct{ cols, rows int }

// getTermSize returns the size of the terminal, and 80 or 24 for what is not known.
func getTermSize() windowSize {
	size, _ := terminalSize()
	if size.cols <= 0 {
		size.cols = 80
	}
	if size.rows <= 0 {
		size.rows = 24
	}
	return size
}

func getTermWidth() int { return getTermSize().cols }

// canDrawBar reports whether stdout is a terminal that acts on escape codes.
func canDrawBar() bool {
	if _, ok := terminalSize(); !ok {
		return false
	}
	restore, ok := enableEscapeCodes()
	restore()
	return ok
}

// terminal is the terminal while hp draws in it.
type terminal struct{}

// oldSettings puts the settings of the terminal back; nil while hp has not changed
// them. The end of the run does that, or endWhenBlocked: whoever comes first.
var oldSettings struct {
	sync.Mutex
	restore func(dropKeys bool)
}

// enter disables terminal input processing to prevent keypresses from
// corrupting the display (echo, VDISCARD, VREPRINT, etc.).
func (t *terminal) enter() {
	oldSettings.Lock()
	restoreOutput, _ := enableEscapeCodes()
	restoreInput := disableInputProcessing()
	oldSettings.restore = func(dropKeys bool) {
		restoreInput(dropKeys)
		restoreOutput()
	}
	oldSettings.Unlock()
	fmt.Print(steadyCur)
}

// leave gives the terminal back as it was. dropKeys is for Ctrl+C and Ctrl-Z: what
// was typed before them is not for the shell.
func (t *terminal) leave(dropKeys bool) {
	fmt.Print(defaultCur)
	restoreSettings(dropKeys)
}

// restoreSettings writes nothing, so it also works while the output is blocked.
func restoreSettings(dropKeys bool) {
	oldSettings.Lock()
	defer oldSettings.Unlock()
	if oldSettings.restore != nil {
		oldSettings.restore(dropKeys)
		oldSettings.restore = nil
	}
}

// reserveStatsLine makes room below the bar line, and stays on the bar line.
func reserveStatsLine() {
	fmt.Println()
	fmt.Print(up)
}
