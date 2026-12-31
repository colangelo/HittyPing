package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// cell is one character on the screen and its color ("" for none).
type cell struct {
	r     rune
	color string
}

// emulator is a terminal that knows only what hp writes. Anything else is an
// error, so a new sequence in hp has to be thought about here.
type emulator struct {
	w, h     int
	rows     [][]cell
	row, col int
	color    string

	// Terminals differ in what a character in the last column does: most wrap
	// when the next one comes, some at once.
	wrapsAtOnce bool
	wrapNext    bool

	// onStats is called each time hp has drawn the stats line and is back on
	// the bar: the only sequence that ends in a move to a column from 1 on.
	onStats func()
	onMark  func() // a mark of a script, see blockScript
	unknown []string
	above   []string // the rows over the cursor after resizeTo
}

func newEmulator(w, h int, wrapsAtOnce bool) *emulator {
	e := &emulator{w: w, h: h, wrapsAtOnce: wrapsAtOnce}
	for range h {
		e.rows = append(e.rows, blankRow(w))
	}
	return e
}

func blankRow(w int) []cell {
	row := make([]cell, w)
	for i := range row {
		row[i].r = ' '
	}
	return row
}

func (e *emulator) lineFeed() {
	if e.row++; e.row == e.h {
		e.row--
		e.rows = append(e.rows[1:], blankRow(e.w))
	}
}

func (e *emulator) put(r rune) {
	if e.wrapNext {
		e.wrapNext, e.col = false, 0
		e.lineFeed()
	}
	e.rows[e.row][e.col] = cell{r, e.color}
	switch {
	case e.col+1 < e.w:
		e.col++
	case e.wrapsAtOnce:
		e.col = 0
		e.lineFeed()
	default:
		e.wrapNext = true
	}
}

func (e *emulator) write(out string) {
	for len(out) > 0 {
		if strings.HasPrefix(out, "\033[") {
			end := strings.IndexFunc(out[2:], func(r rune) bool { return r >= '@' && r <= '~' })
			if end < 0 {
				e.unknown = append(e.unknown, out)
				return
			}
			e.control(out[2:2+end], out[2+end])
			out = out[3+end:]
			continue
		}
		r, size := utf8.DecodeRuneInString(out)
		out = out[size:]
		switch {
		case r == '\n':
			e.wrapNext = false
			e.lineFeed()
		case r == '\r':
			e.wrapNext, e.col = false, 0
		case r < ' ' || r == utf8.RuneError:
			e.unknown = append(e.unknown, fmt.Sprintf("%q", r))
		default:
			e.put(r)
		}
	}
}

func (e *emulator) control(args string, final byte) {
	n, err := strconv.Atoi(args)
	switch {
	case final == 'm':
		switch args {
		case "0":
			e.color = ""
		case "1", "31", "32", "33", "35", "90":
			e.color = strings.TrimPrefix(e.color+" "+args, " ")
		default:
			e.unknown = append(e.unknown, args+"m")
		}
	case final == 'K' && args == "":
		copy(e.rows[e.row][e.col:], blankRow(e.w-e.col))
	case final == 'A' && (args == "" || n > 0):
		e.row, e.wrapNext = max(0, e.row-max(n, 1)), false
	case final == 'B' && (args == "" || n > 0):
		e.row, e.wrapNext = min(e.h-1, e.row+max(n, 1)), false
	case final == 'G' && err == nil:
		e.col, e.wrapNext = min(max(n, 1), e.w)-1, false
		if n > 0 && e.onStats != nil {
			e.onStats()
		}
	case final == 'z' && e.onMark != nil:
		e.onMark()
	case final == 'q' && (args == "0 " || args == "2 "): // cursor shape
	default:
		e.unknown = append(e.unknown, args+string(final))
	}
}

// text is the screen without the blanks at the end of rows and below the last one.
func (e *emulator) text() string {
	var b strings.Builder
	for _, row := range e.rows {
		line := make([]rune, len(row))
		for i, c := range row {
			line[i] = c.r
		}
		b.WriteString(strings.TrimRight(string(line), " ") + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// The emulator itself: both ways to wrap, scrolling, erasing, moving.
func TestEmulator(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
		atOnce         bool
	}{
		{"wraps with the next character", "abcd\r\nx", "abcd\nx", false},
		{"wraps at once", "abcd\r\nx", "abcd\n\nx", true},
		{"wraps a long line", "abcdef", "abcd\nef", false},
		{"scrolls", "a\r\nb\r\nc\r\nd", "b\nc\nd", false},
		{"moves up, to a column, erases", "abc\r\nxyz\033[A\033[2G\033[K", "a\nxyz", false},
		{"column 0 is column 1", "abc\033[0G\033[K", "", false},
		{"does not move out of the screen", "\033[A\033[Aa\033[B\033[B\033[B\033[Bb", "a\n\n b", false},
		{"moves several rows", "a\r\nb\r\n\033[2Ax\033[2By", "x\nb\n y", false},
		{"colors take no room", "\033[31m\033[1m!\033[0m", "!", false},
	} {
		e := newEmulator(4, 3, tc.atOnce)
		e.write(tc.in)
		if got := e.text(); got != tc.want || len(e.unknown) > 0 {
			t.Errorf("%s: got\n%s\nwant\n%s\nunknown: %q", tc.name, got, tc.want, e.unknown)
		}
	}
	e := newEmulator(4, 3, false)
	if e.write("\033[2J\t"); len(e.unknown) != 2 {
		t.Errorf("unknown: %q; want the two sequences that hp does not use", e.unknown)
	}
}
