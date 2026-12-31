package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// blockView draws several targets in place. Each has two rows: its name with the
// live numbers, and its bar. Column k of every bar is the same moment, so the
// bars go on together: when all are full, a new block starts below, and a bar
// that is full before the others waits.
//
// The cursor rests on the row below the block and moves by rows relative to it.
// So hp needs no place of its own on the screen, and what a shell prints does not
// land in a bar.
type blockView struct {
	o        *options
	bars     []*bar
	terminal terminal
	out      strings.Builder // one update, written at once

	size      windowSize // for which the block was drawn
	stride    int        // rows from one target to the next
	showIPs   bool
	nameWidth int

	lines *plainView // instead of the block, once the window is too small
}

// bar is what the block shows of one target.
type bar struct {
	*watch
	firstProto int      // the one of the header
	results    []result // in this block, and those that wait for the next one
	drawn      int      // how many of them are on the screen
}

// fits reports whether the window has room for n targets, without empty rows.
func (w windowSize) fits(n int) bool { return w.cols >= 20 && w.rows >= 2*n+1 }

func (w windowSize) tooSmall(n int) {
	fmt.Fprintf(os.Stderr, "The window has %d columns and %d rows, %d bars need 20 and %d: hp writes lines instead\n", w.cols, w.rows, n, 2*n+1)
}

func (v *blockView) start(ws []*watch) {
	for _, w := range ws {
		v.bars = append(v.bars, &bar{watch: w, firstProto: w.target.proto})
	}
	v.terminal.enter()
	if v.o.showsHeader() {
		printTargets(ws)
	}
	if v.o.showsLegend() {
		printLegend(*v.o.useBraille)
	}
	v.drawBlock(false)
	v.flush()
}

func (v *blockView) result(w *watch, r result) {
	if v.lines != nil {
		v.lines.result(w, r)
		return
	}
	i := v.index(w)
	v.bars[i].results = append(v.bars[i].results, r)
	v.update(i, false)
	v.flush()
}

// downgraded shows the new protocol in the row of the name.
func (v *blockView) downgraded(w *watch) {
	if v.lines != nil {
		v.lines.downgraded(w)
		return
	}
	v.update(v.index(w), false)
	v.flush()
}

func (v *blockView) pause() {
	if v.lines == nil {
		v.terminal.leave(true)
	}
}

func (v *blockView) unpause() {
	if v.lines == nil {
		v.terminal.enter()
	}
}

// redraw starts a new block, below what the shell has written.
func (v *blockView) redraw() {
	if v.lines == nil {
		v.size = getTermSize()
		v.repeat()
		v.flush()
	}
}

func (v *blockView) finish(interrupted bool) {
	if v.lines != nil {
		v.lines.finish(interrupted)
		return
	}
	for i := range v.bars {
		v.update(i, true)
	}
	v.flush()
	if v.lines != nil {
		v.lines.finish(interrupted)
		return
	}
	if !*v.o.silent {
		printTable(watches(v.bars))
	}
	v.terminal.leave(interrupted)
}

func watches(bars []*bar) (ws []*watch) {
	for _, b := range bars {
		ws = append(ws, b.watch)
	}
	return ws
}

func (v *blockView) index(w *watch) int {
	return slices.IndexFunc(v.bars, func(b *bar) bool { return b.watch == w })
}

func (v *blockView) flush() {
	fmt.Print(v.out.String())
	v.out.Reset()
}

// perCell is how many requests one character shows.
func (v *blockView) perCell() int {
	if *v.o.useBraille {
		return 2
	}
	return 1
}

// perRow is how many requests a bar shows. It uses all columns but the last, as
// a character there wraps at once in some terminals.
func (v *blockView) perRow() int { return (v.size.cols - 1) * v.perCell() }

// update brings the two rows of a target up to date. last is the end of the run:
// a request that still waits for its pair in a braille cell gets half a cell.
func (v *blockView) update(i int, last bool) {
	if size := getTermSize(); size != v.size {
		v.size = size
		v.repeat()
	}
	if v.lines != nil {
		return
	}
	if !v.turn(last) {
		b := v.bars[i]
		column := b.drawn/v.perCell() + 1
		up := (len(v.bars) - i) * v.stride
		if v.stride == 3 {
			up-- // no empty row after the last target
		}
		fmt.Fprintf(&v.out, "\033[%dA\r%s%s%s\033[%dG%s\033[%dB\r", up, v.nameRow(b), clearLn, down, column, v.nextCells(b, last), up-1)
	}
	for v.turn(last) {
	}
}

// turn starts a new block when every bar is full and one has more. The full
// block stays as it is, with the numbers it had.
func (v *blockView) turn(last bool) bool {
	more := false
	for _, b := range v.bars {
		if b.drawn < v.perRow() {
			return false
		}
		waiting := len(b.results) - b.drawn
		more = more || waiting >= v.perCell() || last && waiting > 0
	}
	if more {
		v.nextBlock(v.perRow(), last)
	}
	return more
}

// nextCells returns the cells of a bar that are not on the screen yet and have
// room, and counts them as drawn.
func (v *blockView) nextCells(b *bar, last bool) string {
	var cells strings.Builder
	for b.drawn < v.perRow() {
		switch waiting := b.results[b.drawn:]; {
		case v.perCell() == 1 && len(waiting) > 0:
			cells.WriteString(blockCell(waiting[0]))
			b.drawn++
		case v.perCell() == 2 && len(waiting) > 1:
			cells.WriteString(getBrailleChar(waiting[0].height(), waiting[1].height()))
			b.drawn += 2
		case last && len(waiting) > 0:
			cells.WriteString(getBrailleHalf(waiting[0].height()))
			b.drawn += 2
			b.results = append(b.results, result{}) // the other half
		default:
			return cells.String()
		}
	}
	return cells.String()
}

// repeat starts a new block with what the current one has, as far as it fits
// into the window: the screen around the old one has changed.
func (v *blockView) repeat() {
	most, least := 0, len(v.bars[0].results)
	for _, b := range v.bars {
		most, least = max(most, b.drawn), min(least, b.drawn)
	}
	// All bars lose the same moments, and none a result that was never shown.
	v.nextBlock(min(max(0, most-v.perRow()), least), false)
}

// nextBlock starts a block below the current one, without the oldest results. Two
// empty rows set them apart, as one can stand between two targets.
func (v *blockView) nextBlock(drop int, last bool) {
	if !v.size.fits(len(v.bars)) {
		v.leave()
		return
	}
	for _, b := range v.bars {
		b.results = append(b.results[:0], b.results[drop:]...)
	}
	v.out.WriteString("\n\n")
	v.drawBlock(last)
}

func (v *blockView) drawBlock(last bool) {
	v.stride = 2
	if v.size.rows >= 3*len(v.bars) {
		v.stride = 3
	}
	v.layOutNames()
	for i, b := range v.bars {
		if i > 0 && v.stride == 3 {
			v.out.WriteString("\n")
		}
		b.drawn = 0
		fmt.Fprintf(&v.out, "\r%s%s\n%s\n", clearLn, v.nameRow(b), v.nextCells(b, last))
	}
}

// leave goes on with lines for the rest of the run, first with the results that
// are not on the screen yet.
func (v *blockView) leave() {
	v.flush()
	v.terminal.leave(false)
	v.size.tooSmall(len(v.bars))
	v.lines = newLines(v.o, watches(v.bars))
	type waiting struct {
		w *watch
		r result
	}
	var all []waiting
	for _, b := range v.bars {
		for _, r := range b.results[b.drawn:] {
			all = append(all, waiting{b.watch, r})
		}
	}
	slices.SortStableFunc(all, func(a, b waiting) int { return a.r.sentAt.Compare(b.r.sentAt) })
	for _, x := range all {
		v.lines.result(x.w, x.r)
	}
}

// statsRoom is the room for the numbers next to a name. Without it, the names go
// without their IPs.
const statsRoom = 44

func (v *blockView) layOutNames() {
	for _, v.showIPs = range []bool{true, false} {
		v.nameWidth = 0
		for _, b := range v.bars {
			_, width := v.label(b)
			v.nameWidth = max(v.nameWidth, width)
		}
		if v.nameWidth+2+statsRoom < v.size.cols {
			return
		}
	}
}

// label is what the row of a target starts with: its name, its IP, and the
// protocol once that is not the one of the header.
func (v *blockView) label(b *bar) (text string, width int) {
	name := b.target.name()
	text, width = bold+name+reset, textWidth(name)
	if ip := b.target.shownIP(); ip != "" && v.showIPs {
		text += fmt.Sprintf(" %s[%s%s%s]%s", gray, reset, ip, gray, reset)
		width += len(ip) + 3
	}
	if b.target.proto != b.firstProto {
		proto := protoNames[b.target.proto]
		text += fmt.Sprintf(" %s(%s)%s", yellow, proto, reset)
		width += len(proto) + 3
	}
	return text, width
}

// nameRow stops one column short of the edge, as the bar does.
func (v *blockView) nameRow(b *bar) string {
	text, width := v.label(b)
	return truncateToWidth(text+strings.Repeat(" ", max(0, v.nameWidth-width)+2)+statsLine(b.stats, v.size.cols), v.size.cols-1)
}
