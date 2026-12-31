package main

import (
	"fmt"
	"os"
)

// view is how a run is shown.
type view interface {
	start(ws []*watch)
	result(w *watch, r result)
	downgraded(w *watch)
	pause()                  // before Ctrl-Z stops hp
	unpause()                // after it
	redraw()                 // after hp was stopped, also from outside
	finish(interrupted bool) // by Ctrl+C
}

// newView returns the live bar for a terminal, and plain lines for a pipe, a file
// or a console that knows no escape codes. It switches the colors off where they
// do not belong. --json wins over both. targets is how many run, which can be 1
// also when several were given.
func (o *options) newView(targets int) view {
	if *o.json {
		return newJSONView(o)
	}
	onTerminal := canDrawBar()
	if !onTerminal || os.Getenv("NO_COLOR") != "" {
		noColors()
	}
	size := getTermSize()
	switch {
	case onTerminal && !o.several:
		return &liveView{o: o}
	case onTerminal && size.fits(targets):
		return &blockView{o: o, size: size}
	case onTerminal:
		size.tooSmall(targets)
	}
	return &plainView{o: o}
}

// liveView draws the bar and the stats line of one target in place.
type liveView struct {
	o        *options
	w        *watch
	terminal terminal
}

func (v *liveView) start(ws []*watch) {
	v.w = ws[0]
	v.terminal.enter()
	if v.o.showsHeader() {
		printHeader(v.w.target)
	}
	if v.o.showsLegend() {
		printLegend(*v.o.useBraille)
	}
	reserveStatsLine()
}

func (v *liveView) result(w *watch, r result) {
	addCell(w.stats, r)
	printDisplay(w.stats)
}

func (v *liveView) downgraded(w *watch) {
	if v.o.showsHeader() {
		fmt.Println()
		printDowngrade(w.target)
		printHeader(w.target)
		reserveStatsLine()
	}
}

func (v *liveView) pause() {
	fmt.Println() // the shell writes below the bar
	v.terminal.leave(true)
}

func (v *liveView) unpause() { v.terminal.enter() }

func (v *liveView) redraw() {
	fmt.Print(col0 + clearLn)
	reserveStatsLine()
	redrawDisplay(v.w.stats)
}

func (v *liveView) finish(interrupted bool) {
	flushPending(v.w.stats)
	printDisplay(v.w.stats)
	if !*v.o.silent {
		fmt.Println() // from the bar to the stats line
		printFinal(v.w.target.name(), v.w.stats)
	}
	v.terminal.leave(interrupted)
}

// plainView writes one line per request, for logs, scripts and agents. It
// writes no escape codes and leaves the terminal alone.
type plainView struct {
	o         *options
	ws        []*watch
	nameWidth int
}

// newLines returns the view for a run that goes on with lines: no header.
func newLines(o *options, ws []*watch) *plainView {
	v := &plainView{o: o}
	v.name(ws)
	return v
}

func (v *plainView) name(ws []*watch) {
	v.ws = ws
	for _, w := range ws {
		v.nameWidth = max(v.nameWidth, textWidth(w.target.name()))
	}
}

func (v *plainView) start(ws []*watch) {
	v.name(ws)
	switch {
	case v.o.showsHeader() && v.o.several:
		printTargets(ws)
	case v.o.showsHeader():
		printTarget(ws[0].target)
	}
}

func (v *plainView) result(w *watch, r result) {
	outcome := "lost"
	if r.err == nil {
		outcome = fmt.Sprintf("%d ms", r.rtt.Milliseconds())
	}
	if v.o.several {
		outcome = fmt.Sprintf("%s  %s", padded(w.target.name(), v.nameWidth), outcome)
	}
	stdout.printf("%s  %s\n", r.sentAt.Format("2006-01-02 15:04:05"), outcome)
}

func (v *plainView) downgraded(w *watch) {
	switch {
	case v.o.showsHeader() && v.o.several:
		stdout.printf("%s↓ %s: downgrading to %s (3 initial failures)%s\n", yellow, w.target.name(), protoNames[w.target.proto], reset)
	case v.o.showsHeader():
		printDowngrade(w.target)
		printTarget(w.target)
	}
}

func (v *plainView) pause()   {}
func (v *plainView) unpause() {}
func (v *plainView) redraw()  {}

func (v *plainView) finish(bool) {
	switch {
	case *v.o.silent:
	case v.o.several:
		printTable(v.ws)
	default:
		printFinal(v.ws[0].target.name(), v.ws[0].stats)
	}
}
