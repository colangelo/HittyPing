package main

import (
	"fmt"
	"os"
)

// view is how a run is shown.
type view interface {
	start(t *target)
	result(s *stats, r result)
	downgraded(t *target)
	pause()          // before Ctrl-Z stops hp
	unpause()        // after it
	redraw(s *stats) // after hp was stopped, also from outside
	finish(t *target, s *stats)
}

// newView returns the live bar for a terminal, and plain lines for a pipe, a file
// or a console that knows no escape codes. It switches the colors off where they
// do not belong. --json wins over both.
func (o *options) newView() view {
	if *o.json {
		return newJSONView(o)
	}
	onTerminal := canDrawBar()
	if !onTerminal || os.Getenv("NO_COLOR") != "" {
		noColors()
	}
	if onTerminal {
		return &liveView{o: o}
	}
	return plainView{o}
}

// liveView draws the bar and the stats line in place.
type liveView struct {
	o        *options
	terminal terminal
}

func (v *liveView) start(t *target) {
	v.terminal.enter()
	if v.o.showsHeader() {
		printHeader(t)
	}
	if v.o.showsLegend() {
		printLegend(*v.o.useBraille)
	}
	reserveStatsLine()
}

func (v *liveView) result(s *stats, r result) {
	addCell(s, r)
	printDisplay(s)
}

func (v *liveView) downgraded(t *target) {
	if v.o.showsHeader() {
		fmt.Println()
		printDowngrade(t)
		printHeader(t)
		reserveStatsLine()
	}
}

func (v *liveView) pause() {
	fmt.Println() // the shell writes below the bar
	v.terminal.leave()
}

func (v *liveView) unpause() { v.terminal.enter() }

func (v *liveView) redraw(s *stats) {
	fmt.Print(col0 + clearLn)
	reserveStatsLine()
	redrawDisplay(s)
}

func (v *liveView) finish(t *target, s *stats) {
	flushPending(s)
	printDisplay(s)
	if !*v.o.silent {
		fmt.Println() // from the bar to the stats line
		printFinal(t.name(), s)
	}
	v.terminal.leave()
}

// plainView writes one line per request, for logs, scripts and agents. It
// writes no escape codes and leaves the terminal alone.
type plainView struct{ o *options }

func (v plainView) start(t *target) {
	if v.o.showsHeader() {
		printTarget(t)
	}
}

func (v plainView) result(_ *stats, r result) {
	outcome := "lost"
	if r.err == nil {
		outcome = fmt.Sprintf("%d ms", r.rtt.Milliseconds())
	}
	fmt.Printf("%s  %s\n", r.sentAt.Format("2006-01-02 15:04:05"), outcome)
}

func (v plainView) downgraded(t *target) {
	if v.o.showsHeader() {
		printDowngrade(t)
		printTarget(t)
	}
}

func (v plainView) pause()          {}
func (v plainView) unpause()        {}
func (v plainView) redraw(_ *stats) {}

func (v plainView) finish(t *target, s *stats) {
	if !*v.o.silent {
		printFinal(t.name(), s)
	}
}
