//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/creack/pty"
	flag "github.com/spf13/pflag"
)

// blockScript is a run of the block with made-up results. The test binary draws
// it in a process of its own in a terminal, and the test says from the same
// events what must be on the screen after each.
type blockScript struct {
	Args       string
	Names, IPs []string
	Cols, Rows int
	Events     []blockEvent
}

// blockEvent is one of: a result, a new window size, Ctrl-Z and fg, the end.
type blockEvent struct {
	Target     int
	MS         int // of a result; -1 for a lost request
	Cols, Rows int
	Suspend    bool
	End        bool
}

const (
	eventMark  = "\033[1z"
	shellLines = "[1]+  Stopped  hp\n$ fg\n"
)

func init() {
	scripts["block"] = func() {
		var sc blockScript
		text, err := os.ReadFile(os.Getenv("HP_TEST_BLOCK"))
		if err != nil {
			panic(err)
		}
		if err := json.Unmarshal(text, &sc); err != nil {
			panic(err)
		}
		sc.draw()
	}
}

func (sc blockScript) draw() {
	resize := func(cols, rows int) {
		if err := pty.Setsize(os.Stdout, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)}); err != nil {
			panic(err)
		}
	}
	resize(sc.Cols, sc.Rows)
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	if err := flags.Parse(strings.Fields(sc.Args)); err != nil {
		panic(err)
	}
	o.several = true
	var targets []*target
	for i, name := range sc.Names {
		targets = append(targets, &target{host: name, ip: sc.IPs[i], proto: protoHTTPS})
	}
	m := newMonitor(o, o.newView(len(targets)), targets...)
	m.view.start(m.watches)
	fmt.Print(eventMark)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, e := range sc.Events {
		switch {
		case e.End:
			*o.silent = true
			m.view.finish(false)
		case e.Suspend:
			m.view.pause()
			fmt.Print(shellLines)
			m.view.unpause()
			m.view.redraw()
		case e.Cols > 0:
			resize(e.Cols, e.Rows)
		default:
			w := m.watches[e.Target]
			r := result{sentAt: at.Add(time.Duration(w.stats.count+w.stats.failures) * time.Second), proto: protoHTTPS, rtt: time.Duration(e.MS) * time.Millisecond}
			if e.MS < 0 {
				r.rtt, r.err = 0, errors.New("lost")
			}
			m.handle(w, r)
		}
		fmt.Print(eventMark)
	}
}

// run returns what the script writes, with the line ends of the terminal.
func (sc blockScript) run(t *testing.T) string {
	t.Helper()
	text, err := json.Marshal(sc)
	if err != nil {
		t.Fatal(err)
	}
	// In a file: Linux takes at most 128 KB in one variable.
	path := filepath.Join(t.TempDir(), "script")
	if err := os.WriteFile(path, text, 0o600); err != nil {
		t.Fatal(err)
	}
	return startInPTY(t, sc.Cols, []string{"HP_TEST_SCRIPT=block", "HP_TEST_BLOCK=" + path}).finish()
}

// blockModel is what must be on the screen: first the rows that never change
// again, then the current block, then the row of the cursor. In a block, every
// target has its name and as many rows of its bar as the longest bar needs, up to
// what the window has room for.
type blockModel struct {
	sc       blockScript
	size     windowSize // known to the view
	perCell  int
	above    []string
	results  [][]int // of each target, all of them
	first    int     // the first result of the current block
	upToDate []int   // how many results the numbers of the row count
	rows     []modelRows
	ended    bool
}

// modelRows are the rows of a target, kept while nothing of it changes. bar has a
// line end after each row.
type modelRows struct {
	first, upToDate, results, barRows int
	size                              windowSize
	ended                             bool
	name, bar                         string
}

func (m *blockModel) perRow() int { return (m.size.cols - 1) * m.perCell }

func (m *blockModel) emptyRows() bool { return m.size.rows >= 3*len(m.sc.Names) }

// mostRows is how many rows a bar can have: one row of the window is the cursor's.
func (m *blockModel) mostRows() int {
	rows, n := m.size.rows-1, len(m.sc.Names)
	if m.emptyRows() {
		rows -= n - 1
	}
	return rows/n - 1
}

// barRows is how many rows each bar has now.
func (m *blockModel) barRows() int {
	need := 1
	for need < m.mostRows() && slices.ContainsFunc(m.results, func(ms []int) bool {
		more := len(ms) - m.first - need*m.perRow()
		return more >= m.perCell || m.ended && more > 0
	}) {
		need++
	}
	return need
}

func (m *blockModel) room() int { return m.barRows() * m.perRow() }

func (m *blockModel) shown(target int) int {
	return min(len(m.results[target])-m.first, m.room()) / m.perCell * m.perCell
}

func (m *blockModel) label(i int, ip bool) string {
	if !ip {
		return m.sc.Names[i]
	}
	return m.sc.Names[i] + " [" + m.sc.IPs[i] + "]"
}

// numbers are those of the first n results.
func numbers(ms []int) string {
	lost, sum, low, high, last := 0, 0, 0, 0, 0
	for _, v := range ms {
		if v < 0 {
			lost++
			continue
		}
		if low == 0 || v < low {
			low = v
		}
		sum, high, last = sum+v, max(high, v), v
	}
	return fmt.Sprintf("%d/%d (%2d%%) lost; %d/%d/%dms; last: %dms", lost, len(ms), lost*100/max(1, len(ms)), low, sum/max(1, len(ms)-lost), high, last)
}

func (m *blockModel) bar(target int) string {
	ms := m.results[target][m.first:]
	n := m.shown(target)
	rows := make([]strings.Builder, m.barRows())
	rtt := func(v int) time.Duration {
		if v < 0 {
			return -1
		}
		return time.Duration(v) * time.Millisecond
	}
	for i := 0; i < n; i += m.perCell {
		row := &rows[i/m.perRow()]
		switch {
		case m.perCell == 2:
			row.WriteString(getBrailleChar(rtt(ms[i]), rtt(ms[i+1])))
		case ms[i] < 0:
			row.WriteString("!")
		default:
			row.WriteString(getBlock(rtt(ms[i])))
		}
	}
	if m.ended && n < m.room() && len(ms) > n {
		rows[n/m.perRow()].WriteString(getBrailleHalf(rtt(ms[n])))
	}
	var all strings.Builder
	for i := range rows {
		all.WriteString(ansiEscape.ReplaceAllString(rows[i].String(), "") + "\n")
	}
	return all.String()
}

func (m *blockModel) block() (lines []string) {
	width, ips := 0, true
	for _, ips = range []bool{true, false} {
		width = 0
		for i := range m.sc.Names {
			width = max(width, len(m.label(i, ips)))
		}
		if width+2+44 <= m.size.cols-1 {
			break
		}
	}
	for i := range m.sc.Names {
		if i > 0 && m.emptyRows() {
			lines = append(lines, "")
		}
		old := m.rows[i]
		now := modelRows{first: m.first, upToDate: m.upToDate[i], results: len(m.results[i]), barRows: m.barRows(), size: m.size, ended: m.ended, name: old.name, bar: old.bar}
		if now != old {
			name := fmt.Sprintf("%-*s  %s", width, m.label(i, ips), numbers(m.results[i][:m.upToDate[i]]))
			now.name, now.bar = strings.TrimRight(name[:min(len(name), m.size.cols-1)], " "), m.bar(i)
			m.rows[i] = now
		}
		lines = append(append(lines, now.name), strings.Split(strings.TrimSuffix(now.bar, "\n"), "\n")...)
	}
	return lines
}

func (m *blockModel) full() bool {
	for i := range m.results {
		if m.shown(i) < m.mostRows()*m.perRow() {
			return false
		}
	}
	return true
}

// turn leaves the full block and starts the next one, if it is time.
func (m *blockModel) turn() bool {
	if !m.full() {
		return false
	}
	waits := false
	for i := range m.results {
		n := len(m.results[i]) - m.first - m.room()
		waits = waits || n >= m.perCell || m.ended && n > 0
	}
	if waits {
		// The rest at the end is in the new block, and so is its half cell.
		ended := m.ended
		m.ended = false
		full := m.block()
		m.ended = ended
		m.above = append(append(m.above, full...), "", "")
		m.first += m.room()
		m.count()
	}
	return waits
}

func (m *blockModel) count() {
	for i := range m.results {
		m.upToDate[i] = len(m.results[i])
	}
}

// repeat starts a block of a new size, or after the shell's lines. It has the last
// row of the one before, which had these rows and results.
func (m *blockModel) repeat(old []string, before []int, rows int, size windowSize) {
	m.above = append(old, "", "")
	oldRow := m.perRow()
	m.size = size
	most, least := 0, 1<<30
	for i := range before {
		n := min(before[i]-m.first, rows*oldRow) / m.perCell * m.perCell
		most, least = max(most, n), min(least, n)
	}
	drop := 0
	for most-drop > oldRow {
		drop += oldRow
	}
	m.first += min(max(drop, most-m.mostRows()*m.perRow()), least)
	m.count()
}

// check replays out and compares the whole screen after every event.
func (sc blockScript) check(t *testing.T, out string, textAbove int, wrapsAtOnce bool) {
	t.Helper()
	m := &blockModel{sc: sc, size: windowSize{sc.Cols, sc.Rows}, perCell: 1, results: make([][]int, len(sc.Names)), upToDate: make([]int, len(sc.Names)), rows: make([]modelRows, len(sc.Names))}
	if strings.Contains(sc.Args, "-b") {
		m.perCell = 2
	}
	e := newEmulator(sc.Cols, sc.Rows, wrapsAtOnce)
	for i := range textAbove {
		m.above = append(m.above, fmt.Sprintf("line %d", i))
		e.write(m.above[i] + "\r\n")
	}
	if !strings.Contains(sc.Args, "-q") {
		m.above = append(m.above, fmt.Sprintf("HittyPing (v%s) %d targets (HTTPS)", version, len(sc.Names)))
	}
	event := -1
	window := m.size
	e.onMark = func() {
		if t.Failed() || event >= len(sc.Events) {
			return
		}
		if event >= 0 {
			switch ev := sc.Events[event]; {
			case ev.End:
				m.ended = true
				for m.turn() {
				}
				m.count()
			case ev.Suspend:
				old := append(m.above, m.block()...)
				if window != m.size { // while hp was stopped
					old = e.above
				}
				m.repeat(append(old, strings.Split(strings.TrimSuffix(shellLines, "\n"), "\n")...), lengths(m.results), m.barRows(), window)
			case ev.Cols > 0:
				// The terminal cuts, and hp does not know it yet.
				window = windowSize{ev.Cols, ev.Rows}
				e.resizeTo(ev.Cols, ev.Rows)
				event++
				return
			default:
				before, rows, full := lengths(m.results), m.barRows(), m.full()
				m.results[ev.Target] = append(m.results[ev.Target], ev.MS)
				if window != m.size {
					m.repeat(e.above, before, rows, window)
				} else if m.barRows() > rows {
					m.count() // the whole block is drawn again
				} else if !full || !m.turn() { // a result that fills the block is in its numbers
					m.upToDate[ev.Target]++
				}
				for m.turn() {
				}
			}
		}
		m.above = m.above[max(0, len(m.above)-e.h):] // the rest is out of sight
		want := append(slices.Clone(m.above), m.block()...)
		row := len(want)
		scrolled := max(0, row-e.h+1)
		want = want[scrolled:]
		if got := e.text(); got != strings.TrimRight(strings.Join(want, "\n"), "\n") {
			t.Errorf("event %d %+v, wraps at once %v, screen:\n%s\nwant:\n%s", event, sc.Events[max(event, 0)], wrapsAtOnce, got, strings.Join(want, "\n"))
		}
		if e.row != row-scrolled || e.col != 0 {
			t.Errorf("event %d: the cursor is at row %d, column %d; want %d, 0", event, e.row, e.col, row-scrolled)
		}
		event++
	}
	e.write(out)
	if len(e.unknown) > 0 || event != len(sc.Events) {
		t.Errorf("%d events drawn; want %d. Unknown: %q", event, len(sc.Events), e.unknown)
	}
}

func lengths(all [][]int) (ns []int) {
	for _, r := range all {
		ns = append(ns, len(r))
	}
	return ns
}

// resizeTo cuts or pads the columns, as xterm does, and takes rows away above
// when the cursor would be outside. above is then what is over the cursor.
func (e *emulator) resizeTo(cols, rows int) {
	e.resize(cols)
	for len(e.rows) > rows {
		if e.row < rows {
			e.rows = e.rows[:rows]
			break
		}
		e.rows, e.row = e.rows[1:], e.row-1
	}
	for len(e.rows) < rows {
		e.rows = append(e.rows, blankRow(cols))
	}
	e.h = rows
	all := strings.Split(e.text()+strings.Repeat("\n", rows), "\n")
	e.above = all[:e.row]
}

// events makes up n results for each target. All of a target are in order, and
// one target can be up to lag results behind the others.
func events(seed int64, targets, n, lag int) (evs []blockEvent) {
	rnd := rand.New(rand.NewSource(seed))
	sent := make([]int, targets)
	for len(evs) < targets*n {
		i := rnd.Intn(targets)
		if i == 0 && rnd.Intn(4) > 0 { // the slow one
			i = rnd.Intn(targets)
		}
		if sent[i] == n || sent[i] >= slices.Min(sent)+lag {
			continue
		}
		sent[i]++
		evs = append(evs, blockEvent{Target: i, MS: []int{7, 60, 120, 180, 350, 420, 700, 1500, -1}[rnd.Intn(9)]})
	}
	return evs
}

var exampleNames = []string{"www.example.com", "api.example.com", "cdn.example.net", "db.example.org", "example.org",
	"mail.example.org", "login.example.com", "status.example.net", "img.example.net", "eu.example.com"}

func script(args string, targets, cols, rows int, evs []blockEvent) blockScript {
	sc := blockScript{Args: args, Names: exampleNames[:targets], Cols: cols, Rows: rows, Events: evs}
	for i := range targets {
		sc.IPs = append(sc.IPs, fmt.Sprintf("192.0.2.%d", i+7))
	}
	return sc
}

// The whole screen after every result, for all shapes of a block: on an empty
// screen and at the end of a full one, with bars of several rows, over several
// blocks, with a target that is behind by more than a row, and to the last half cell.
func TestBlock_Screen(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args                        string
		targets, cols, rows, n, lag int
	}{
		{"", 2, 80, 24, 170, 3},
		{"", 5, 80, 24, 100, 3},
		{"", 10, 80, 24, 100, 3},
		{"-q", 1, 80, 24, 100, 1},
		{"-q", 3, 39, 24, 130, 60},
		{"", 3, 39, 7, 130, 5},
		{"-q", 2, 20, 6, 70, 50},
		{"-q -b", 3, 39, 24, 233, 100},
		{"-b", 2, 20, 5, 99, 9},
		{"-b", 10, 100, 30, 201, 9},
		// Up to 1, 2, 4 and 10 rows for each bar, over several blocks.
		{"-q", 2, 20, 7, 150, 30},
		{"-q -b", 3, 20, 12, 401, 90},
		{"", 2, 39, 12, 660, 100},
		{"-q", 2, 39, 24, 500, 60},
		// A half cell at the end, alone in a new row and in a new block.
		{"-q -b", 2, 20, 12, 2*38 + 1, 5},
		{"-q -b", 2, 20, 12, 4*38 + 1, 5},
	} {
		t.Run(fmt.Sprintf("%d in %dx%d %s", tc.targets, tc.cols, tc.rows, tc.args), func(t *testing.T) {
			t.Parallel()
			evs := append(events(int64(tc.cols), tc.targets, tc.n, tc.lag), blockEvent{End: true})
			sc := script(tc.args, tc.targets, tc.cols, tc.rows, evs)
			out := sc.run(t)
			sc.check(t, out, 0, false)
			sc.check(t, out, 30, true)
		})
	}
}

// The window changes and Ctrl-Z comes at any moment: what is on the screen stays,
// and a new block with the same time axis starts below.
func TestBlock_ResizeAndSuspend(t *testing.T) {
	t.Parallel()
	sizes := []windowSize{{80, 24}, {39, 24}, {60, 12}, {30, 9}, {100, 40}, {20, 7}}
	for seed := range int64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rnd := rand.New(rand.NewSource(seed))
			args := []string{"-q", "-q -b"}[seed%2]
			var evs []blockEvent
			for i, ev := range events(seed, 3, 150, 1+rnd.Intn(60)) {
				if i > 0 && rnd.Intn(40) == 0 {
					s := sizes[rnd.Intn(len(sizes))]
					evs = append(evs, blockEvent{Cols: s.cols, Rows: s.rows}, ev)
					continue
				}
				if evs = append(evs, ev); rnd.Intn(60) == 0 {
					if rnd.Intn(2) == 0 {
						s := sizes[rnd.Intn(len(sizes))]
						evs = append(evs, blockEvent{Cols: s.cols, Rows: s.rows})
					}
					evs = append(evs, blockEvent{Suspend: true})
				}
			}
			sc := script(args, 3, sizes[seed%6].cols, sizes[seed%6].rows, append(evs, blockEvent{End: true}))
			out := sc.run(t)
			sc.check(t, out, 0, false)
			sc.check(t, out, 30, true)
		})
	}
}

// partialCode is an escape code of which only the start has come.
var partialCode = regexp.MustCompile("\x1b(\\[[0-9 ]*)?$")

// screen is what the terminal shows of the output so far.
func (p *ptyRun) screen(cols, rows int) string {
	p.t.Helper()
	e := newEmulator(cols, rows, false)
	out := partialCode.ReplaceAllString(p.output(), "")
	for i := max(0, len(out)-utf8.UTFMax); i < len(out); i++ {
		if utf8.RuneStart(out[i]) && !utf8.FullRuneInString(out[i:]) {
			out = out[:i]
		}
	}
	e.write(out)
	if len(e.unknown) > 0 {
		p.t.Errorf("hp wrote what no test knows: %q", e.unknown)
	}
	return e.text()
}

// The height at which the empty rows go, and at which the bars go.
func TestBlock_HeightLimits(t *testing.T) {
	t.Parallel()
	for _, n := range []int{2, 5} {
		for _, tc := range []struct {
			cols, rows int
			want       string
		}{{80, 3 * n, "empty rows"}, {80, 3*n - 1, "bars"}, {20, 2*n + 1, "bars"}, {80, 2 * n, "lines"}, {19, 3 * n, "lines"}} {
			t.Run(fmt.Sprintf("%d in %dx%d", n, tc.cols, tc.rows), func(t *testing.T) {
				t.Parallel()
				var evs []blockEvent
				for i := range n {
					evs = append(evs, blockEvent{Target: i, MS: 7})
				}
				out := strings.ReplaceAll(script("-q", n, tc.cols, tc.rows, evs).run(t), eventMark, "")
				e := newEmulator(200, 50, false) // wide: the lines do not wrap
				e.write(out)
				rows := strings.Split(e.text(), "\n")
				switch tc.want {
				case "empty rows":
					if len(rows) != 3*n-1 || rows[2] != "" || rows[1] != "▁" || rows[3*n-2] != "▁" {
						t.Errorf("screen:\n%s\nwant an empty row between two targets", e.text())
					}
				case "bars":
					if len(rows) != 2*n || slices.Contains(rows, "") {
						t.Errorf("screen:\n%s\nwant no empty rows", e.text())
					}
				case "lines":
					why := fmt.Sprintf("The window has %d columns and %d rows, %d bars need 20 and %d: hp writes lines instead", tc.cols, tc.rows, n, 2*n+1)
					if len(rows) != 1+n || rows[0] != why || rows[1] != "2026-01-02 03:04:05  www.example.com  7 ms" {
						t.Errorf("screen:\n%s\nwant %q and %d lines", e.text(), why, n)
					}
				}
			})
		}
	}
}

// The window gets too small in the middle of a run: lines from then on, and
// every result is on the screen once, as a cell or as a line.
func TestBlock_TooSmallDuringARun(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ rows, smallCols, smallRows int }{{9, 39, 4}, {9, 19, 24}, {24, 39, 4}} {
		small := windowSize{tc.smallCols, tc.smallRows}
		t.Run(fmt.Sprintf("%d rows to %dx%d", tc.rows, small.cols, small.rows), func(t *testing.T) {
			t.Parallel()
			evs := events(5, 3, 90, 60)
			next := make([]int, 3)
			for i := range evs { // each result of a target has its own latency
				next[evs[i].Target]++
				evs[i].MS = next[evs[i].Target]
			}
			const before = 150
			all := slices.Concat(evs[:before], []blockEvent{{Cols: small.cols, Rows: small.rows}}, evs[before:], []blockEvent{{End: true}})
			parts := strings.SplitAfter(script("-q", 3, 39, tc.rows, all).run(t), eventMark)
			block := strings.Join(parts[:before+2], "")
			lines := strings.ReplaceAll(strings.Join(parts[before+2:], ""), "\r\n", "\n")

			if strings.Count(block+lines, steadyCur) != 1 || strings.Count(block+lines, defaultCur) != 1 {
				t.Error("the terminal is not given back once")
			}
			why := fmt.Sprintf("The window has %d columns and %d rows, 3 bars need 20 and 7: hp writes lines instead\n", small.cols, small.rows)
			if !strings.HasPrefix(lines, defaultCur+why) || strings.Contains(strings.TrimPrefix(lines, defaultCur), "\033[A") {
				t.Errorf("after the change:\n%q\nwant %q and lines", lines, why)
			}
			e := newEmulator(39, 200, false)
			e.onMark = func() {}
			e.write(block)
			screen := strings.Split(e.text(), "\n")
			waited := false
			for i, name := range exampleNames[:3] {
				cells := 0
				for k, row := range screen {
					if !strings.HasPrefix(row, name) {
						continue
					}
					for k++; k < len(screen) && screen[k] != ""; k++ {
						cells += len([]rune(screen[k]))
					}
				}
				waited = waited || cells < strings.Count(fmt.Sprint(evs[:before]), fmt.Sprintf("{%d ", i))
				for _, line := range strings.Split(lines, "\n") {
					if fields := strings.Fields(line); len(fields) == 5 && fields[2] == name {
						if cells++; fields[3] != fmt.Sprint(cells) {
							t.Fatalf("%s: line %q; want result %d", name, line, cells)
						}
					}
				}
				if cells != 90 {
					t.Errorf("%s: %d results shown; want 90", name, cells)
				}
			}
			if waited != (tc.rows == 9) { // where a bar has only one row
				t.Errorf("a result waited for a new block: %v", waited)
			}
		})
	}
}

// Names that do not fit: first the addresses go, in all rows, then the row is cut.
func TestBlock_LongNames(t *testing.T) {
	t.Parallel()
	const long, v6 = "a-very-long-name-of-a-host.example.com", "2001:db8:85a3:8d3:1319:8a2e:370:7348"
	for _, tc := range []struct {
		cols  int
		names []string
		want  string
	}{
		{100, []string{"a.example", "日本.example"}, `a.example [IP]     0/1 ( 0%) lost; 7/7/7ms; last: 7ms
日本.example [IP]  0/1 ( 0%) lost; 7/7/7ms; last: 7ms`},
		{80, []string{long, "b.example"}, `a-very-long-name-of-a-host.example.com  0/1 ( 0%) lost; 7/7/7ms; last: 7ms
b.example                               0/1 ( 0%) lost; 7/7/7ms; last: 7ms`},
		// The numbers get 44 columns next to an address, or it goes.
		{80, []string{"twenty-and-1.example1", "b.example"}, `twenty-and-1.example1 [IP]  0/1 ( 0%) lost; 7/7/7ms; last: 7ms
b.example [IP]              0/1 ( 0%) lost; 7/7/7ms; last: 7ms`},
		{80, []string{"twenty-and-2.example12", "b.example"}, `twenty-and-2.example12  0/1 ( 0%) lost; 7/7/7ms; last: 7ms
b.example               0/1 ( 0%) lost; 7/7/7ms; last: 7ms`},
		{40, []string{long, "b.example"}, `a-very-long-name-of-a-host.example.com
b.example`},
		{20, []string{long, "b.example"}, `a-very-long-name-of
b.example`},
		{40, []string{"a.example", "b.example"}, `a.example  0/1 ( 0%) lost; 7/7/7ms; las
b.example  0/1 ( 0%) lost; 7/7/7ms; las`},
	} {
		sc := blockScript{Args: "-q", Names: tc.names, IPs: []string{"192.0.2.1", "192.0.2.1"}, Cols: tc.cols, Rows: 5, Events: []blockEvent{{MS: 7}, {Target: 1, MS: 7}}}
		if tc.cols == 80 && tc.names[0] == long {
			sc.IPs[1] = v6 // it alone takes the addresses from both rows
		}
		out := sc.run(t)
		for _, wrapsAtOnce := range []bool{false, true} {
			e := newEmulator(tc.cols, 5, wrapsAtOnce)
			e.onMark = func() {}
			e.write(out)
			rows := strings.Split(strings.ReplaceAll(e.text(), "[192.0.2.1]", "[IP]"), "\n")
			if len(rows) != 4 || rows[1] != "▁" || rows[3] != "▁" || rows[0]+"\n"+rows[2] != tc.want {
				t.Errorf("%d columns, screen:\n%s\nwant these names:\n%s", tc.cols, strings.Join(rows, "\n"), tc.want)
			}
		}
	}
}

// One target does not answer: the others go on at every interval.
func TestBlock_SilentTargetHoldsUpNobody(t *testing.T) {
	t.Parallel()
	up, _ := startTCP(t, "plain", nil)
	g := startGate(t, 5)
	args := append([]string{"-1", "-i", "20ms", "-t", "60s", "-c", "60"}, sameColor...)
	p := startInPTY(t, 120, nil, append(args, up, g.addr)...)
	// Up to 5: on a busy machine a later request may arrive first, and then the
	// results after the one it overtook wait.
	silent := regexp.MustCompile(`\n` + regexp.QuoteMeta(g.addr) + ` +([0-5])/([0-5]) .*(\n!{0,5})?$`)
	var screen string
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(screen, "  0/60 ( 0%) lost; "); time.Sleep(20 * time.Millisecond) {
		if screen = p.screen(120, 24); time.Now().After(deadline) {
			t.Fatalf("the other target did not go on:\n%s", screen)
		}
	}
	m := silent.FindStringSubmatch(screen)
	if !strings.Contains(screen, "\n"+strings.Repeat("▁", 60)+"\n") || m == nil || m[1] != m[2] || fmt.Sprint(strings.Count(m[3], "!")) != m[1] {
		t.Errorf("screen:\n%s\nwant 60 cells for one, and at most 5 for the silent one", screen)
	}
	g.open()
	p.finish()
	if screen = p.screen(120, 24); !strings.Contains(screen, "\n"+strings.Repeat("!", 60)+"\n") {
		t.Errorf("at the end:\n%s\nwant all 60 requests of the silent one", screen)
	}
}

// -D: one target steps down, by itself. Its row shows it, and no bar has a hole.
func TestBlock_DowngradeOfOne(t *testing.T) {
	t.Parallel()
	plain, gotPlain := startTCP(t, "plain", nil)
	secure, gotSecure := startTCP(t, "tls", nil)
	args := append([]string{"-D", "-k", "-i", "20ms", "-c", "70"}, sameColor...)
	p := startInPTY(t, 120, nil, append(args, plain, secure)...)
	p.finish()
	screen := p.screen(120, 24)
	rows := strings.Split(screen, "\n")
	if want := "2 targets (HTTPS)"; !strings.HasSuffix(rows[0], want) || strings.Contains(screen, "owngrading") {
		t.Errorf("screen:\n%s\nwant one header with %q", screen, want)
	}
	if !strings.HasPrefix(rows[1], plain+" (HTTP/1.1)  ") || !strings.HasPrefix(rows[4], secure+"  ") {
		t.Errorf("names %q and %q; want the new protocol for the first", rows[1], rows[4])
	}
	bar := strings.TrimLeft(rows[2], "!")
	if lost := len(rows[2]) - len(bar); lost < 3 || bar != strings.Repeat("▁", 70-lost) {
		t.Errorf("bar %q; want at least 3 lost requests, then answers, 70 in all", rows[2])
	}
	if rows[5] != strings.Repeat("▁", 70) || gotSecure.protocols() != "HTTP/1.1" {
		t.Errorf("the other bar is %q; want 70 answers", rows[5])
	}
	if gotPlain.protocols() != "HTTP/1.1" {
		t.Errorf("the first was asked in %q", gotPlain.protocols())
	}
}

// Ctrl-Z, a line for the shell, fg and Ctrl+C, with a shell that has job control.
func TestBlock_CtrlZInAShell(t *testing.T) {
	t.Parallel()
	const cols = 200
	p := startInPTY(t, cols, []string{"HP_TEST_JOB_SHELL=1"}, "-1", "-q", "-i", "1h", "127.0.0.1:1", "127.0.0.1:2")
	// One request to each, and then silence: what is on the screen is known.
	at := p.waitFor(p.waitFor(0, "1/"), "1/")
	p.quiet()
	p.typeKeys("\x1a")
	at = p.waitFor(at, "Stopped  hp\r\n$ ")
	rows := strings.Split(p.screen(cols, 40), "\n")
	if len(rows) != 8 || strings.Trim(rows[4], "!") != "" || rows[5] != "" || rows[6] != "[1]+  Stopped  hp" || rows[7] != "$" {
		t.Fatalf("stopped:\n%s\nwant the shell's lines below the block", strings.Join(rows, "\n"))
	}
	p.typeKeys("fg\n")
	at = p.waitFor(at, "lost;")
	p.typeKeys("keys\n") // must not show
	p.waitFor(at, "lost;")
	p.quiet()
	p.typeKeys("\x03")
	p.finish()
	if now := strings.Split(p.screen(cols, 40), "\n"); !slices.Equal(now[:7], rows[:7]) || now[7] != "$ fg" || now[8] != "" {
		t.Errorf("at the end:\n%s\nwant the first block and the shell's lines unchanged", strings.Join(now, "\n"))
	}
	checkCells(t, p.screen(cols, 40))
}

// checkCells compares the last bar of each target with its row in the summary.
func checkCells(t *testing.T, screen string) {
	t.Helper()
	if strings.Count(screen, "--- 2 targets, hp statistics ---") != 1 {
		t.Fatalf("screen:\n%s\nwant one summary", screen)
	}
	rows := strings.Split(screen, "\n")
	for _, name := range []string{"127.0.0.1:1", "127.0.0.1:2"} {
		cells, requests := -1, -2
		for i, row := range rows {
			switch fields := strings.Fields(row); {
			case !strings.HasPrefix(row, name+" "):
			case strings.Contains(row, "lost;"):
				cells = len(rows[i+1])
			case len(fields) == 5:
				_, _ = fmt.Sscan(fields[1], &requests)
			}
		}
		if cells != requests {
			t.Errorf("%s: %d cells, %d requests in the summary:\n%s", name, cells, requests, screen)
		}
	}
}

func TestBlock_CtrlCAtAnyMoment(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			p := startInPTY(t, 200, nil, "-1", "-i", "10ms", "127.0.0.1:1", "127.0.0.1:2")
			p.waitFor(0, "lost;")
			time.Sleep(time.Duration(i) * 7 * time.Millisecond)
			p.typeKeys("\x03")
			p.finish()
			checkCells(t, p.screen(200, 24))
		})
	}
}
