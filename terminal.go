package main

import "fmt"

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
type terminal struct {
	restoreInput  func(dropKeys bool)
	restoreOutput func()
}

// enter disables terminal input processing to prevent keypresses from
// corrupting the display (echo, VDISCARD, VREPRINT, etc.).
func (t *terminal) enter() {
	t.restoreOutput, _ = enableEscapeCodes()
	t.restoreInput = disableInputProcessing()
	fmt.Print(steadyCur)
}

// leave gives the terminal back as it was. dropKeys is for Ctrl+C and Ctrl-Z: what
// was typed before them is not for the shell.
func (t *terminal) leave(dropKeys bool) {
	fmt.Print(defaultCur)
	t.restoreInput(dropKeys)
	t.restoreOutput()
}

// reserveStatsLine makes room below the bar line, and stays on the bar line.
func reserveStatsLine() {
	fmt.Println()
	fmt.Print(up)
}
