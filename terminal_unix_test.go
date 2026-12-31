//go:build unix

package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// ptyRun is hp in a pseudo terminal.
type ptyRun struct {
	t    *testing.T
	cmd  *exec.Cmd
	tty  *os.File
	mu   sync.Mutex
	out  strings.Builder
	done chan struct{} // closed when hp has closed the terminal
}

func startInPTY(t *testing.T, width int, env []string, args ...string) *ptyRun {
	t.Helper()
	p := &ptyRun{t: t, cmd: hpCommand(env, args...), done: make(chan struct{})}
	ours, theirs := openPTY(t, width)
	p.tty = ours
	p.cmd.Stdin, p.cmd.Stdout, p.cmd.Stderr = theirs, theirs, theirs
	p.cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	err := p.cmd.Start()
	_ = theirs.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.cmd.Process.Kill(); _ = p.tty.Close() })
	go func() {
		defer close(p.done)
		buf := make([]byte, 4096)
		for {
			n, err := p.tty.Read(buf)
			p.mu.Lock()
			p.out.Write(buf[:n])
			p.mu.Unlock()
			if err != nil {
				return // EOF, or EIO on Linux
			}
		}
	}()
	return p
}

func (p *ptyRun) output() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return coverNoise.ReplaceAllString(p.out.String(), "") // see stderrOf
}

// waitFor returns once the output holds text after position from, and the
// position behind it.
func (p *ptyRun) waitFor(from int, text string) int {
	p.t.Helper()
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if i := strings.Index(p.output()[from:], text); i >= 0 {
			return from + i + len(text)
		}
	}
	p.t.Fatalf("no %q in 15 s, output: %q", text, p.output()[from:])
	return 0
}

func (p *ptyRun) typeKeys(keys string) {
	p.t.Helper()
	if _, err := p.tty.WriteString(keys); err != nil {
		p.t.Fatal(err)
	}
}

// finish waits for hp to end and returns all it wrote.
func (p *ptyRun) finish() string {
	p.t.Helper()
	select {
	case <-p.done:
	case <-time.After(20 * time.Second):
		p.t.Fatalf("hp did not end, output: %q", p.output())
	}
	if err := p.cmd.Wait(); err != nil {
		p.t.Errorf("hp: %v", err)
	}
	return p.output()
}

// lostRun says what the screen shows during a run in which every request is lost.
type lostRun struct {
	width   int
	braille bool
	header  string
}

func (r lostRun) cells(requests int, ended bool) int {
	switch {
	case !r.braille:
		return requests
	case ended:
		return (requests + 1) / 2
	}
	return requests / 2
}

// lines are the header, the bar and the stats line after n requests. The bar
// uses all columns but the last one.
func (r lostRun) lines(n int, ended bool) []string {
	var lines []string
	for h := r.header; h != ""; {
		cut := min(len(h), r.width)
		lines, h = append(lines, strings.TrimRight(h[:cut], " ")), h[cut:]
	}
	cells := r.cells(n, ended)
	for ; cells >= r.width-1; cells -= r.width - 1 {
		lines = append(lines, strings.Repeat("!", r.width-1))
	}
	stats := fmt.Sprintf("%d/%d (100%%) lost; 0/0/0ms; last: 0ms", n, n)
	return append(lines, strings.Repeat("!", cells), strings.TrimRight(stats[:min(len(stats), r.width-1)], " "))
}

// replay feeds out to an emulator and compares the whole screen each time that
// hp has drawn a result. above is the number of lines already on the screen.
func (r lostRun) replay(t *testing.T, out string, requests, height, above int, wrapsAtOnce bool) *emulator {
	t.Helper()
	e := newEmulator(r.width, height, wrapsAtOnce)
	var before []string
	for i := range above {
		before = append(before, fmt.Sprintf("line %d", i))
		e.write(before[i] + "\r\n")
	}
	draws := 0
	e.onStats = func() {
		if draws++; t.Failed() {
			return
		}
		n, ended := draws, draws > requests
		want := append(before[:above:above], r.lines(min(n, requests), ended)...)
		want = want[max(0, len(want)-height):]
		if got := e.text(); got != strings.TrimRight(strings.Join(want, "\n"), "\n") {
			t.Errorf("screen of %dx%d after request %d:\n%s\nwant:\n%s", r.width, height, n, got, strings.Join(want, "\n"))
		}
		if row, col := len(want)-2, r.cells(min(n, requests), ended)%(r.width-1); e.row != row || e.col != col {
			t.Errorf("after request %d the cursor is at row %d, column %d; want %d, %d", n, e.row, e.col, row, col)
		}
	}
	e.write(out)
	if len(e.unknown) > 0 {
		t.Errorf("hp wrote what no test knows: %q", e.unknown)
	}
	if draws != requests+1 {
		t.Errorf("hp drew the stats line %d times; want %d", draws, requests+1)
	}
	return e
}

func TestTerminal_BarOverSeveralRows(t *testing.T) {
	t.Parallel()
	header := "HittyPing (v" + version + ") 127.0.0.1:1 (HTTP/1.1)"
	for _, width := range []int{20, 39, 80} {
		for _, braille := range []bool{false, true} {
			t.Run(fmt.Sprintf("width %d braille %v", width, braille), func(t *testing.T) {
				t.Parallel()
				const requests = 175 // odd: the last braille cell is a half one
				args := []string{"-1", "-i", "10ms", "-c", fmt.Sprint(requests), "127.0.0.1:1"}
				if braille {
					args = append(args, "-b")
				}
				p := startInPTY(t, width, nil, args...)
				p.waitFor(0, "lost;")
				p.typeKeys("keys\n") // must not show
				out := p.finish()
				r := lostRun{width, braille, header}
				for _, wrapsAtOnce := range []bool{false, true} {
					// On an empty screen, at the bottom of a full one, and on a
					// screen that is lower than the bar.
					r.replay(t, out, requests, 24, 0, wrapsAtOnce)
					r.replay(t, out, requests, 24, 30, wrapsAtOnce)
					r.replay(t, out, requests, 5, 0, wrapsAtOnce)
				}
			})
		}
	}
}

// gate is a server that loses every request: the first ones at once, the others
// when it lets them go. So a test can do something between two results without
// a race.
type gate struct {
	addr    string
	arrived atomic.Int32
	pass    chan struct{} // lets one request go, or all when it is closed
	open    func()
}

func startGate(t *testing.T, first int) *gate {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := &gate{addr: l.Addr().String(), pass: make(chan struct{})}
	g.open = sync.OnceFunc(func() { close(g.pass) })
	t.Cleanup(func() { g.open(); _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				if int(g.arrived.Add(1)) > first {
					<-g.pass
				}
				_ = c.Close()
			}()
		}
	}()
	return g
}

// startHeld starts hp with a request count of total. It returns when hp has
// drawn the first results, or a few more, and all others wait at the gate.
func startHeld(t *testing.T, width, first, total int, start func(width int, args ...string) *ptyRun) (p *ptyRun, open func()) {
	t.Helper()
	g := startGate(t, first)
	p = start(width, "-1", "-q", "-i", "10ms", "-t", "60s", "-c", fmt.Sprint(total), g.addr)
	for deadline := time.Now().Add(20 * time.Second); int(g.arrived.Load()) < total; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d requests arrived; want %d", g.arrived.Load(), total)
		}
	}
	// hp draws in the order of sending. On a busy machine an early request may
	// arrive late and wait at the gate, and hold back the results after it.
	for p.quiet(); p.draws() < first; p.quiet() {
		g.pass <- struct{}{}
	}
	return p, g.open
}

// draws is how often hp has drawn the stats line.
func (p *ptyRun) draws() int { return strings.Count(p.output(), "lost;") }

// quiet waits until nothing has come for 200 ms and returns the length of the output.
func (p *ptyRun) quiet() int {
	n := -1
	for n != len(p.output()) {
		n = len(p.output())
		time.Sleep(200 * time.Millisecond)
	}
	return n
}

// resize cuts or pads the rows, as xterm does. (Other terminals wrap them anew.)
func (e *emulator) resize(w int) {
	for i, row := range e.rows {
		e.rows[i] = append(row, blankRow(max(0, w-e.w))...)[:w]
	}
	e.w, e.col, e.wrapNext = w, min(e.col, w-1), false
}

// The window changes in the middle of a run. The rows that are there stay, the
// bar goes on in the new width, and there is one stats line, right below it.
func TestTerminal_Resize(t *testing.T) {
	t.Parallel()
	const total = 100
	for _, tc := range []struct {
		from, to int
	}{
		{20, 40},
		{60, 40}, // the bar has not reached column 40
		{40, 20}, // it is past column 20
		{40, 31}, // the next cell would be in the last column
	} {
		t.Run(fmt.Sprintf("%d to %d", tc.from, tc.to), func(t *testing.T) {
			t.Parallel()
			p, open := startHeld(t, tc.from, 30, total, func(width int, args ...string) *ptyRun {
				return startInPTY(t, width, nil, args...)
			})
			cut := p.quiet()
			if err := pty.Setsize(p.tty, &pty.Winsize{Rows: 24, Cols: uint16(tc.to)}); err != nil {
				t.Fatal(err)
			}
			open()
			out := p.finish()

			for _, wrapsAtOnce := range []bool{false, true} {
				e := newEmulator(tc.from, 24, wrapsAtOnce)
				n := 0
				e.onStats = func() { n++ }
				e.write(out[:cut])
				e.resize(tc.to)
				before := n
				e.onStats = func() {
					n = min(n+1, total)
					want := strings.Join(resizedLines(tc.from, tc.to, before, n), "\n")
					if got := e.text(); got != want && !t.Failed() {
						t.Errorf("after request %d (resize after %d), wraps at once %v:\n%s\nwant:\n%s", n, before, wrapsAtOnce, got, want)
					}
				}
				e.write(out[cut:])
				if n != total || len(e.unknown) > 0 {
					t.Errorf("%d results drawn; want %d. Unknown: %q", n, total, e.unknown)
				}
			}
		})
	}
}

// resizedLines are the bar and the stats line after n lost requests, when the
// width went from one to the other after the first before.
func resizedLines(from, to, before, n int) []string {
	var rows []int
	col, width := 0, from
	rows = append(rows, 0)
	for i := range n {
		if i == before {
			width = to
			if col >= width-1 { // no room for the next cell
				rows, col = append(rows, 0), 0
			}
		}
		col++
		rows[len(rows)-1] = col
		if col >= width-1 {
			rows, col = append(rows, 0), 0
		}
	}
	var lines []string
	for _, cells := range rows {
		lines = append(lines, strings.Repeat("!", min(cells, to)))
	}
	stats := fmt.Sprintf("%d/%d (100%%) lost; 0/0/0ms; last: 0ms", n, n)
	return append(lines, strings.TrimRight(stats[:min(len(stats), to-1)], " "))
}

func init() {
	outputRead = func() {
		for range 5000 {
			if n, err := unix.IoctlGetInt(syscall.Stdout, unix.TIOCOUTQ); err != nil || n == 0 {
				return
			}
			time.Sleep(time.Millisecond)
		}
	}
	if os.Getenv("HP_TEST_JOB_SHELL") != "" {
		jobShell()
	}
}

// typedAhead is what a shell would read now: keys that were typed while hp ran.
func typedAhead() string {
	keys := make([]byte, 100)
	_ = syscall.SetNonblock(0, true)
	n, _ := syscall.Read(0, keys)
	return string(keys[:max(n, 0)])
}

// jobShell is what TestTerminal_SuspendAndResume needs of a shell: it runs hp
// as a job, says when hp stops, and resumes it when a line is typed.
func jobShell() {
	signal.Ignore(syscall.SIGTTOU) // or taking the terminal back would stop the shell
	foreground := func(group int) { _ = unix.IoctlSetPointerInt(0, unix.TIOCSPGRP, group) }
	cmd := hpCommand([]string{"HP_TEST_JOB_SHELL="}, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Foreground: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	typed := bufio.NewReader(os.Stdin)
	for {
		var ws syscall.WaitStatus
		if _, err := syscall.Wait4(cmd.Process.Pid, &ws, syscall.WUNTRACED, nil); err == syscall.EINTR {
			continue
		}
		foreground(syscall.Getpgrp())
		if ws&0xff != 0x7f { // not stopped
			if keys := typedAhead(); keys != "" {
				fmt.Printf("[typed: %q]", keys)
			}
			os.Exit(ws.ExitStatus())
		}
		fmt.Print("\n[1]+  Stopped  hp\n$ ")
		_, _ = typed.ReadString('\n')
		foreground(cmd.Process.Pid)
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGCONT)
	}
}

// Ctrl-Z in the middle of a row, a line for the shell, and on. The bar goes on
// below the shell's lines with the row it was in.
func TestTerminal_SuspendAndResume(t *testing.T) {
	t.Parallel()
	for _, braille := range []bool{false, true} {
		t.Run(fmt.Sprintf("braille %v", braille), func(t *testing.T) {
			t.Parallel()
			const width, first, total = 39, 50, 99
			p, open := startHeld(t, width, first, total, func(width int, args ...string) *ptyRun {
				if braille {
					args = append(args, "-b")
				}
				return startInPTY(t, width, []string{"HP_TEST_JOB_SHELL=1"}, args...)
			})
			show := func() string {
				e := newEmulator(width, 24, false)
				e.write(p.output())
				if len(e.unknown) > 0 {
					t.Errorf("hp wrote what no test knows: %q", e.unknown)
				}
				return e.text()
			}
			drawn := p.draws()
			r := lostRun{width, braille, ""}
			before := r.lines(drawn, false)

			p.typeKeys("\x1a")
			at := p.waitFor(0, "Stopped  hp\r\n$ ")
			shell := append(before[:len(before):len(before)], "[1]+  Stopped  hp")
			if got, want := show(), strings.Join(append(shell[:len(shell):len(shell)], "$"), "\n"); got != want {
				t.Fatalf("suspended:\n%s\nwant:\n%s", got, want)
			}

			p.typeKeys("fg\n") // the terminal shows it: its modes are back
			p.waitFor(at, "last:")
			p.typeKeys("keys\n") // and this not
			p.quiet()
			row := before[len(before)-2:]
			resumed := append(shell[:len(shell):len(shell)], "$ fg")
			if got, want := show(), strings.Join(append(resumed[:len(resumed):len(resumed)], row...), "\n"); got != want {
				t.Fatalf("resumed:\n%s\nwant:\n%s", got, want)
			}

			open()
			p.finish()
			// The rows of the whole run, without the full ones above the shell's lines.
			after := append(resumed, r.lines(total, true)[len(before)-2:]...)
			if got, want := show(), strings.Join(after, "\n"); !strings.HasPrefix(got, want+"\n--- ") {
				t.Errorf("at the end:\n%s\nwant:\n%s\nand the summary", got, want)
			}
		})
	}
}

// Ctrl+C and Ctrl-Z while the terminal still has output to show: all of it comes,
// with one target and with two. Without NOFLSH the terminal drops it: macOS mostly
// at Ctrl+C.
func TestTerminal_KeysKeepTheOutput(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"\x03", "\x1a"} {
		for _, targets := range [][]string{{"127.0.0.1:1"}, {"127.0.0.1:1", "127.0.0.1:2"}} {
			t.Run(fmt.Sprintf("%q %d", key, len(targets)), func(t *testing.T) {
				t.Parallel()
				p := startInPTY(t, 200, []string{"HP_TEST_JOB_SHELL=1"}, append([]string{"-1", "-i", "10ms"}, targets...)...)
				p.waitFor(0, "lost;")
				p.mu.Lock() // nobody reads
				time.Sleep(150 * time.Millisecond)
				_, err := p.tty.WriteString(key)
				time.Sleep(50 * time.Millisecond)
				p.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				if key == "\x1a" {
					at := p.waitFor(0, "Stopped  hp\r\n$ ")
					// Each bar has what its numbers say.
					var bars, numbers []int
					for _, row := range strings.Split(p.screen(200, 60), "\n") {
						if row != "" && strings.Trim(row, "!") == "" {
							bars = append(bars, len(row))
						}
						if i := strings.Index(row, " (100%) lost;"); i > 0 {
							var n int
							_, _ = fmt.Sscan(row[strings.LastIndex(row[:i], "/")+1:i], &n)
							numbers = append(numbers, n)
						}
					}
					if len(bars) != len(targets) || !slices.Equal(bars, numbers) {
						t.Errorf("bars of %v cells, numbers %v:\n%s", bars, numbers, p.screen(200, 60))
					}
					p.typeKeys("fg\n")
					p.waitFor(at, "lost;")
					p.typeKeys("\x03")
				}
				p.finish()
				if len(targets) == 2 {
					checkCells(t, p.screen(200, 60))
				} else {
					checkBar(t, p.screen(200, 60))
				}
			})
		}
	}
}

// checkBar compares the last bar of one target with the summary.
func checkBar(t *testing.T, screen string) {
	t.Helper()
	cells, requests := -1, -2
	for _, row := range strings.Split(screen, "\n") {
		if row != "" && strings.Trim(row, "!") == "" {
			cells = len(row)
		}
		if strings.Contains(row, " requests, ") {
			_, _ = fmt.Sscan(row, &requests)
		}
	}
	if cells != requests {
		t.Errorf("%d cells, %d requests in the summary:\n%s", cells, requests, screen)
	}
}

func TestTerminal_CtrlCAtAnyMoment(t *testing.T) {
	t.Parallel()
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			p := startInPTY(t, 200, nil, "-1", "-i", "10ms", "127.0.0.1:1")
			p.waitFor(0, "lost;")
			time.Sleep(time.Duration(i) * 7 * time.Millisecond)
			p.typeKeys("\x03")
			p.finish()
			checkBar(t, p.screen(200, 24))
		})
	}
}

// What was typed while hp ran is not for the shell after Ctrl+C or Ctrl-Z: it
// would run it.
func TestTerminal_TypedKeysDoNotReachTheShell(t *testing.T) {
	t.Parallel()
	for _, targets := range [][]string{{"127.0.0.1:1"}, {"127.0.0.1:1", "127.0.0.1:2"}} {
		t.Run(fmt.Sprint(len(targets)), func(t *testing.T) {
			t.Parallel()
			p := startInPTY(t, 200, []string{"HP_TEST_JOB_SHELL=1"}, append([]string{"-1", "-i", "1h"}, targets...)...)
			p.waitFor(0, "1/")
			p.typeKeys("early\n\x1a")
			at := p.waitFor(0, "Stopped  hp\r\n$ ")
			p.quiet()
			if more := p.output()[at:]; more != "" {
				t.Fatalf("the shell went on by itself: %q", more)
			}
			p.typeKeys("fg\n")
			p.waitFor(at, "lost;")
			p.typeKeys("late\n\x03")
			if out := p.finish(); strings.Contains(out, "typed:") {
				t.Errorf("the shell got the keys: %q", out[max(0, len(out)-60):])
			}
		})
	}
}
