package main

import "fmt"

// getTermWidth returns the width of the terminal, 80 when it is not known.
func getTermWidth() int {
	if cols, ok := terminalWidth(); ok && cols > 0 {
		return cols
	}
	return 80
}

// canDrawBar reports whether stdout is a terminal that acts on escape codes.
func canDrawBar() bool {
	if _, ok := terminalWidth(); !ok {
		return false
	}
	restore, ok := enableEscapeCodes()
	restore()
	return ok
}

// terminal is the terminal while hp draws in it.
type terminal struct {
	restoreInput, restoreOutput func()
}

// enter disables terminal input processing to prevent keypresses from
// corrupting the display (echo, VDISCARD, VREPRINT, etc.).
func (t *terminal) enter() {
	t.restoreOutput, _ = enableEscapeCodes()
	t.restoreInput = disableInputProcessing()
	fmt.Print(steadyCur)
}

// leave gives the terminal back as it was.
func (t *terminal) leave() {
	fmt.Print(defaultCur)
	t.restoreInput()
	t.restoreOutput()
}

// reserveStatsLine makes room below the bar line, and stays on the bar line.
func reserveStatsLine() {
	fmt.Println()
	fmt.Print(up)
}
