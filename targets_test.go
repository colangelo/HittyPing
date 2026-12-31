package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	flag "github.com/spf13/pflag"
)

// A name that does not resolve is one line on stderr. The others run, and the
// exit code tells it at the end.
func TestTargets_OneDoesNotResolve(t *testing.T) {
	t.Parallel()
	const cannot = "Error: cannot resolve no-such-host.invalid: "
	stdout, stderr, code := runHP(t, nil, "-1", "-c", "1", "127.0.0.1:1", "-q", "no-such-host.invalid")
	if code != 1 || !strings.Contains(stdout, "127.0.0.1:1  lost\n\n--- 1 target, hp statistics ---\n") {
		t.Errorf("exit %d, stdout %q; want 1, and a run with one target", code, stdout)
	}
	if !strings.HasPrefix(stderr, cannot) || strings.Count(stderr, "\n") != 1 {
		t.Errorf("stderr %q; want one line that starts with %q", stderr, cannot)
	}
	stdout, stderr, code = runHP(t, nil, "-1", "-c", "1", "no-such-host.invalid", "nor-this-one.invalid")
	if code != 1 || stdout != "" || strings.Count(stderr, "Error: cannot resolve ") != 2 || strings.Count(stderr, "\n") != 2 {
		t.Errorf("none resolves: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

// Wrong use is refused before a target is asked, also one that is fine.
func TestTargets_RefusedBeforeARequest(t *testing.T) {
	t.Parallel()
	addr, got := startTCP(t, "plain", nil)
	proxy := "HTTPS_PROXY=http://" + closedPort(t)
	for _, tc := range []struct{ env, args, want string }{
		{"", "-1 " + addr + " localhost http://" + addr, "Error: the target " + addr + " is given twice\n"},
		{proxy, "-3 " + addr + " a.test", "Error: HTTP/3 cannot go through a proxy, and one is set for a.test: use -2, or add the host to NO_PROXY to connect directly\n"},
		{"", "-1 " + addr + " ftp://a.test", "Error: hp speaks only HTTP and HTTPS, not ftp://\n"},
	} {
		stdout, stderr, code := runHP(t, strings.Fields(tc.env), append(strings.Fields(tc.args), "-c", "1")...)
		if code != 1 || stdout != "" || stderr != tc.want {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want 1 and %q", tc.args, code, stdout, stderr, tc.want)
		}
	}
	if n := got.conns.Load(); n != 0 {
		t.Errorf("%d connections; want none", n)
	}
	// Two paths of one host are two targets.
	if stdout, stderr, code := runHP(t, nil, "-1", "-c", "1", addr+"/a", addr+"/b"); code != 0 || !strings.Contains(stdout, "--- 2 targets,") {
		t.Errorf("two paths: exit %d, stderr %q", code, stderr)
	}
}

func TestTargets_ExitCode(t *testing.T) {
	t.Parallel()
	up, _ := startTCP(t, "plain", nil)
	down := closedPort(t)
	const unknown = " no-such-host.invalid"
	for args, want := range map[string]int{
		up + " " + down:                             0,
		"--max-loss 100 " + up + " " + down:         0,
		"--max-loss 60 " + up + " " + down:          3, // 50 % of all requests, but 100 % of one target
		"--max-loss 60 " + down + " " + up:          3,
		"--max-loss 0 " + up + " " + up + "/health": 0,
		up + unknown: 1,
		"--max-loss 0 " + up + " " + down + unknown: 1, // before 3
		"--max-loss x " + up + " " + down:           2,
		"--json -Q --max-loss 0 " + up + " " + down: 3,
	} {
		t.Run(args, func(t *testing.T) {
			t.Parallel()
			if _, stderr, code := runHP(t, nil, append([]string{"-1", "-c", "2", "-i", "10ms"}, strings.Fields(args)...)...); code != want {
				t.Errorf("exit %d, stderr %q; want %d", code, stderr, want)
			}
		})
	}
}

// Through a pipe: a line for each result with the name of its target, without
// escape codes. Results of two targets come in any order, those of one do not.
func TestTargets_Lines(t *testing.T) {
	t.Parallel()
	up, _ := startTCP(t, "plain", nil)
	up = "localhost" + portOf(up)
	const down = "127.0.0.1:1"
	stdout, stderr, code := runHP(t, nil, "-1", "-c", "40", "-i", "10ms", "-b", "--legend", up, down)
	if code != 0 || stderr != "" || strings.ContainsAny(stdout, "\033\r") {
		t.Errorf("exit %d, stderr %q, output:\n%s", code, stderr, stdout)
	}
	line := regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d  (\S+ *)  (\d+ ms|lost)$`)
	lines := strings.Split(stdout, "\n")
	if want := "HittyPing (v" + version + ") 2 targets (HTTP/1.1)"; lines[0] != want {
		t.Errorf("header %q; want %q", lines[0], want)
	}
	count := map[string]int{}
	last := map[string]string{}
	for i, l := range lines[1:81] {
		m := line.FindStringSubmatch(l)
		if m == nil || len(m[1]) != len(up) || (m[2] == "lost") != strings.HasPrefix(m[1], down) || l[:19] < last[m[1]] {
			t.Fatalf("line %d: %q", i, l)
		}
		count[m[1]]++
		last[m[1]] = l[:19]
	}
	if len(count) != 2 || count[up] != 40 {
		t.Errorf("lines of the targets: %v; want 40 of each", count)
	}
	if lines[81] != "" || lines[82] != "--- 2 targets, hp statistics ---" {
		t.Errorf("after the lines: %q", lines[81:])
	}

	// With -q and -Q only the lines are left.
	stdout, _, _ = runHP(t, nil, "-1", "-Q", "-c", "2", "-i", "10ms", up, down)
	if n := strings.Count(stdout, "\n"); n != 4 || strings.Contains(stdout, "Hitty") {
		t.Errorf("-Q: %q; want 4 lines", stdout)
	}
}

// The lines of --json are those of one target, for each target.
func checkTargetsJSON(t *testing.T, stdout string, names ...string) {
	t.Helper()
	lines := strings.SplitAfter(strings.TrimSuffix(stdout, "\n"), "\n")
	lines[len(lines)-1] += "\n"
	for i, name := range names {
		mine := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return !strings.Contains(l, `"target":"`+name+`"`) })
		if len(mine) < 2 {
			t.Fatalf("%d lines of %s", len(mine), name)
		}
		readJSON(t, strings.Join(mine, ""))
		if at := len(lines) - len(names) + i; mine[len(mine)-1] != lines[at] {
			t.Errorf("line %d is %q; want the summary of %s", at, lines[at], name)
		}
	}
}

func TestTargets_JSON(t *testing.T) {
	t.Parallel()
	secure, _ := startTCP(t, "tls", nil)
	flaky, _ := startTCP(t, "tls", func(http.ResponseWriter, *http.Request) {
		if time.Now().UnixNano()%3 == 0 {
			panic(http.ErrAbortHandler)
		}
	})
	stdout, stderr, code := runHP(t, nil, "--json", "-k", "-c", "20", "-i", "10ms", secure, flaky, "127.0.0.1:1")
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	checkTargetsJSON(t, stdout, secure, flaky, "127.0.0.1:1")
	if n := strings.Count(stdout, "\n"); n != 63 {
		t.Errorf("%d lines; want 3 x 20 and 3 summaries", n)
	}
}

func init() {
	for name, args := range map[string]string{"script-targets": "", "script-targets-timing": "--timing"} {
		scripts[name] = func() { drawTargets(args) }
	}
}

// drawTargets prints the summary of a good, a flapping and a dead target.
func drawTargets(args string) {
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	_ = flags.Parse(strings.Fields(args))
	o.several = true
	m := newMonitor(o, newLines(o, nil), &target{host: "a.example"}, &target{host: "flapping.example", path: "/health"}, &target{host: "dead.example"})
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range 90 {
		for k, w := range m.watches {
			ms := time.Duration(20+i*37%200) * time.Millisecond
			r := result{sentAt: at.Add(time.Duration(i) * 40 * time.Second), rtt: ms, timing: timing{connect: ms / 4, tls: ms / 4, firstByte: ms / 2}}
			if k == 1 && i%30 > 25 || k == 2 {
				r = result{sentAt: r.sentAt, err: errors.New("lost")}
			}
			recordResult(w.stats, r)
		}
	}
	for _, w := range m.watches {
		closePeriods(w.stats)
	}
	printTable(m.watches)
}

// Many requests to many targets: the block keeps one row of results for each.
func TestBlock_KeepsOneRow(t *testing.T) {
	for _, args := range []string{"", "-b"} {
		flags := flag.NewFlagSet("hp", flag.ContinueOnError)
		o := defineFlags(flags)
		if err := flags.Parse(strings.Fields(args)); err != nil {
			t.Fatal(err)
		}
		o.several = true
		var targets []*target
		for i := range 10 {
			targets = append(targets, &target{host: fmt.Sprintf("%d.test", i), proto: protoHTTPS})
		}
		v := &blockView{o: o, size: getTermSize()}
		m := newMonitor(o, v, targets...)
		row := v.perRow()
		captureStdout(t, func() {
			v.start(m.watches)
			for i := range 20 * row {
				for _, w := range m.watches {
					m.handle(w, result{rtt: time.Duration(i%900) * time.Millisecond, proto: protoHTTPS})
				}
			}
		})
		for _, b := range v.bars {
			if len(b.results) > row+v.perCell() || cap(b.results) > 4*row || b.stats.count != 20*row || len(b.stats.blocks) > 0 {
				t.Errorf("%q: %d results kept, room for %d, %d counted; want one row of %d", args, len(b.results), cap(b.results), b.stats.count, row)
			}
		}
	}
}

// A probe that found nothing is not the last one: hp looks again after the next
// lost request, as the host may be back with another protocol.
func TestTargets_ProbesAgain(t *testing.T) {
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	if err := flags.Parse([]string{"-D"}); err != nil {
		t.Fatal(err)
	}
	o.several = true
	l, err := net.Listen("tcp", closedPort(t)) // the port that opens later
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	_ = l.Close()
	m := newMonitor(o, newLines(o, nil), &target{host: addr, proto: protoHTTPS}, &target{host: "b.test", proto: protoHTTPS})
	m.loop.done, m.loop.quit = make(chan func() bool), make(chan struct{})
	defer close(m.loop.quit)
	w := m.watches[0]
	lose := func(n int) {
		for range n {
			m.handle(w, result{err: io.EOF, proto: protoHTTPS})
		}
		select {
		case done := <-m.loop.done:
			done()
		case <-time.After(20 * time.Second):
			t.Fatal("no probe")
		}
	}
	captureStdout(t, func() {
		lose(3)
		if w.target.proto != protoHTTPS {
			t.Errorf("nobody answers, and hp goes on with %s", protoNames[w.target.proto])
		}
		if l, err = net.Listen("tcp", addr); err != nil {
			t.Skipf("the port is taken: %v", err)
		}
		defer func() { _ = l.Close() }()
		go func() { _ = http.Serve(l, nil) }()
		lose(1)
	})
	if w.target.proto != protoHTTP1 {
		t.Errorf("the host answers over plain HTTP, and hp goes on with %s", protoNames[w.target.proto])
	}
}

// Every bar goes on while hp looks for a lower protocol for one target, and an
// answer that comes meanwhile keeps the protocol.
func TestTargets_AnswerDuringADowngrade(t *testing.T) {
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	if err := flags.Parse([]string{"-D"}); err != nil {
		t.Fatal(err)
	}
	o.several = true
	plain, _ := startTCP(t, "plain", nil)
	for _, answered := range []bool{false, true} {
		m := newMonitor(o, newLines(o, nil), &target{host: plain, proto: protoHTTPS}, &target{host: "b.test", proto: protoHTTPS})
		m.loop.done, m.loop.quit = make(chan func() bool), make(chan struct{})
		w := m.watches[0]
		out := captureStdout(t, func() {
			for range 5 { // one probe, however many are lost meanwhile
				m.handle(w, result{err: io.EOF, proto: protoHTTPS})
			}
			if answered {
				m.handle(w, result{rtt: time.Millisecond, proto: protoHTTPS})
			}
			(<-m.loop.done)()
			select {
			case <-m.loop.done:
				t.Error("more than one probe")
			case <-time.After(200 * time.Millisecond):
			}
		})
		close(m.loop.quit)
		want := protoHTTP1
		if answered {
			want = protoHTTPS
		}
		if w.target.proto != want || strings.Contains(out, "downgrading to HTTP/1.1") == answered {
			t.Errorf("answered %v: now %s, output:\n%s", answered, protoNames[w.target.proto], out)
		}
	}
}
