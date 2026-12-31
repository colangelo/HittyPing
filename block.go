package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
)

// blockView draws several targets in place. Each has a row with its name and the
// live numbers, and below it its bar. A bar goes on in a new row below its first
// one, and then all bars get one: the same row and column of every bar is the same
// moment. When the window has no room for more rows and all bars are full, a new
// block starts below, and a bar that is full before the others waits.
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
	rows      int        // of each bar
	rowSize   int        // how many requests a row of the current block shows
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

// perRow is how many requests a row of a bar shows. It uses all columns but the
// last, as a character there wraps at once in some terminals.
func (v *blockView) perRow() int { return (v.size.cols - 1) * v.perCell() }

// gap is how many empty rows stand between two targets.
func (v *blockView) gap() int {
	if v.size.rows >= 3*len(v.bars) {
		return 1
	}
	return 0
}

// below is how many rows under the name of target i the cursor rests.
func (v *blockView) below(i int) int {
	n := len(v.bars)
	return (n-i)*(1+v.rows) + (n-1-i)*v.gap()
}

// maxRows is how many rows each bar can have, so that the block and the cursor fit
// into the window.
func (v *blockView) maxRows() int {
	n := len(v.bars)
	return max(1, (v.size.rows-1-(n-1)*v.gap())/n-1)
}

// neededRows is how many rows the bar with the most results needs.
func (v *blockView) neededRows(last bool) int {
	most := 0
	for _, b := range v.bars {
		cells := len(b.results) / v.perCell()
		if last {
			cells = (len(b.results) + v.perCell() - 1) / v.perCell()
		}
		most = max(most, cells*v.perCell())
	}
	return max(1, (most+v.perRow()-1)/v.perRow())
}

// update brings the rows of a target up to date. last is the end of the run: a
// request that still waits for its pair in a braille cell gets half a cell.
func (v *blockView) update(i int, last bool) {
	if size := getTermSize(); size != v.size {
		v.size = size
		v.repeat()
	}
	if v.lines != nil {
		return
	}
	if !v.makeRoom(last) {
		b := v.bars[i]
		up := v.below(i)
		fmt.Fprintf(&v.out, "\033[%dA\r%s%s", up, v.nameRow(b), clearLn)
		at := 0 // rows below the name
		for {
			row, column := b.drawn/v.perRow()+1, b.drawn%v.perRow()/v.perCell()+1
			cells := v.nextCells(b, last)
			if cells == "" {
				break
			}
			fmt.Fprintf(&v.out, "\033[%dB\033[%dG%s", row-at, column, cells)
			at = row
		}
		fmt.Fprintf(&v.out, "\033[%dB\r", up-at)
	}
	for v.makeRoom(last) {
	}
}

// makeRoom adds rows to all bars when one of them needs more and the window has
// room. Else, when every bar is full and one has more, it starts a new block. The
// full block stays as it is, with the numbers it had.
func (v *blockView) makeRoom(last bool) bool {
	if rows := min(v.neededRows(last), v.maxRows()); rows > v.rows {
		// The new rows come at the bottom, and what is above the block scrolls up.
		v.out.WriteString(strings.Repeat("\n", (rows-v.rows)*len(v.bars)))
		v.rows = rows
		fmt.Fprintf(&v.out, "\033[%dA", v.below(0))
		v.drawRows(last)
		return true
	}
	more := false
	for _, b := range v.bars {
		if b.drawn < v.rows*v.perRow() {
			return false
		}
		waiting := len(b.results) - b.drawn
		more = more || waiting >= v.perCell() || last && waiting > 0
	}
	if more {
		v.nextBlock(v.rows*v.perRow(), last)
	}
	return more
}

// nextCells returns the cells of a bar that are not on the screen yet, up to the
// end of their row, and counts them as drawn.
func (v *blockView) nextCells(b *bar, last bool) string {
	var cells strings.Builder
	end := min(b.drawn/v.perRow()+1, v.rows) * v.perRow()
	for b.drawn < end {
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

// repeat starts a new block with the last row of the current one, as far as it
// fits into the window: the screen around the old one has changed.
func (v *blockView) repeat() {
	most, least := 0, len(v.bars[0].results)
	for _, b := range v.bars {
		most, least = max(most, b.drawn), min(least, b.drawn)
	}
	drop := max(max(0, most-1)/v.rowSize*v.rowSize, most-v.maxRows()*v.perRow())
	// All bars lose the same moments, and none a result that was never shown.
	v.nextBlock(min(drop, least), false)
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
	v.rowSize = v.perRow()
	v.rows = min(v.neededRows(last), v.maxRows())
	v.drawRows(last)
}

// drawRows writes the whole block, from the row of the cursor on.
func (v *blockView) drawRows(last bool) {
	v.layOutNames()
	for i, b := range v.bars {
		if i > 0 && v.gap() > 0 {
			fmt.Fprintf(&v.out, "\r%s\n", clearLn)
		}
		b.drawn = 0
		fmt.Fprintf(&v.out, "\r%s%s\n", clearLn, v.nameRow(b))
		for range v.rows {
			fmt.Fprintf(&v.out, "\r%s%s\n", clearLn, v.nextCells(b, last))
		}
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
