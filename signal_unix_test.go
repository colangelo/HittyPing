//go:build unix

package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// closedPort returns a local address that refuses connections.
func closedPort(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

// firstResult is hp's stdout: drawn is closed once a result is in it, so
// that a test never sends a signal before hp handles signals.
type firstResult struct {
	buf   bytes.Buffer
	drawn chan struct{}
	seen  bool
}

func (w *firstResult) Write(p []byte) (int, error) {
	n, err := w.buf.Write(p)
	if !w.seen && (bytes.Contains(w.buf.Bytes(), []byte("lost")) || bytes.Contains(w.buf.Bytes(), []byte(`"error"`))) {
		w.seen = true
		close(w.drawn)
	}
	return n, err
}

type runningHP struct {
	cmd    *exec.Cmd
	out    firstResult
	errOut bytes.Buffer
	ended  func() // see terminalStdout
}

// startHP starts hp against a closed port at a high rate and returns once it
// has drawn a result. args come last, so they win.
func startHP(t *testing.T, attr *syscall.SysProcAttr, args ...string) *runningHP {
	t.Helper()
	hp := &runningHP{cmd: hpCommand(nil, append([]string{"-1", "-q", "-i", "10ms", closedPort(t)}, args...)...)}
	hp.cmd.Stderr, hp.cmd.SysProcAttr = &hp.errOut, attr
	hp.out.drawn = make(chan struct{})
	hp.ended = terminalStdout(t, hp.cmd, &hp.out)
	hp.start(t)
	return hp
}

// start starts hp and returns once it has shown a result.
func (hp *runningHP) start(t *testing.T) {
	t.Helper()
	if err := hp.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = hp.cmd.Process.Kill() })
	select {
	case <-hp.out.drawn:
	case <-time.After(10 * time.Second):
		t.Fatal("hp drew nothing in 10 s")
	}
}

// wait returns when hp ends, or kills it after 10 s (exit code -1).
func (hp *runningHP) wait() (stdout, stderr string, code int) {
	kill := time.AfterFunc(10*time.Second, func() { _ = hp.cmd.Process.Kill() })
	defer kill.Stop()
	_ = hp.cmd.Wait()
	hp.ended()
	return hp.out.buf.String(), hp.errOut.String(), hp.cmd.ProcessState.ExitCode()
}

// Ctrl+C lands at any moment, also while a result is being added. Under -race
// this fails when a second goroutine touches the stats.
func TestInterrupt_OneSummaryAndNoRace(t *testing.T) {
	for i := range 20 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			hp := startHP(t, nil)
			time.Sleep(time.Duration(i) * 7 * time.Millisecond)
			_ = hp.cmd.Process.Signal(os.Interrupt)
			stdout, stderr, code := hp.wait()
			// 66 is a reported race. stderr alone proves nothing: with -cover,
			// parallel runs print there about the coverage files they share.
			if code != 0 {
				t.Fatalf("exit %d; want 0, stderr:\n%s", code, stderr)
			}
			_, summary, found := strings.Cut(stdout, "hp statistics ---")
			if !found || strings.Contains(summary, "hp statistics ---") {
				t.Fatalf("want one summary, got:\n%s", stdout)
			}
			var total, ok, failed, loss int
			line := strings.SplitN(summary, "\n", 3)[1]
			if _, err := fmt.Sscanf(line, "%d requests, %d ok, %d failed, %d%% loss", &total, &ok, &failed, &loss); err != nil {
				t.Fatalf("summary line %q: %v", line, err)
			}
			if total == 0 || ok != 0 || failed != total || loss != 100 {
				t.Errorf("summary %q; want every request failed", line)
			}
			if live := fmt.Sprintf("%d/%s%d%s", failed, bold, total, reset); !strings.Contains(stdout, live) {
				t.Errorf("summary says %d requests, but no stats line shows them", total)
			}
		})
	}
}

// A run that ends by itself takes the same way out as an interrupted one.
func TestCount_OneSummary(t *testing.T) {
	stdout, stderr, code := runHP(t, nil, "-1", "-q", "-i", "10ms", "-c", "3", closedPort(t))
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q; want exit 0 and no stderr", code, stderr)
	}
	if n := strings.Count(stdout, "3 requests, 0 ok, 3 failed, 100% loss"); n != 1 {
		t.Errorf("summary printed %d times; want once:\n%s", n, stdout)
	}
}

// As under a shell with job control: hp has a process group of its own.
func TestCtrlZ_StopsAndResumes(t *testing.T) {
	t.Parallel()
	hp := startHP(t, &syscall.SysProcAttr{Setpgid: true})
	pid := hp.cmd.Process.Pid
	for round := range 2 {
		time.Sleep(150 * time.Millisecond)
		_ = syscall.Kill(pid, syscall.SIGTSTP)
		var ws syscall.WaitStatus
		// Not ws.Stopped(): on macOS that is false for SIGSTOP.
		for deadline := time.Now().Add(5 * time.Second); ws&0xff != 0x7f; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("Ctrl-Z %d did not stop hp", round+1)
			}
			if _, err := syscall.Wait4(pid, &ws, syscall.WUNTRACED|syscall.WNOHANG, nil); err != nil {
				t.Fatal(err)
			}
		}
		_ = syscall.Kill(pid, syscall.SIGCONT)
	}
	time.Sleep(150 * time.Millisecond)
	_ = hp.cmd.Process.Signal(os.Interrupt)
	stdout, stderr, code := hp.wait()
	if code != 0 || stderr != "" || strings.Count(stdout, "hp statistics ---") != 1 {
		t.Errorf("after two Ctrl-Z, fg and Ctrl+C: exit %d, stderr %q, output:\n%s", code, stderr, stdout)
	}
}

// Nobody can resume hp when it leads the session (ssh -t host hp): Ctrl-Z must
// not stop it, and Ctrl+C must still work.
func TestCtrlZ_IgnoredWithoutAShell(t *testing.T) {
	t.Parallel()
	hp := startHP(t, &syscall.SysProcAttr{Setsid: true})
	_ = hp.cmd.Process.Signal(syscall.SIGTSTP)
	time.Sleep(150 * time.Millisecond)
	_ = hp.cmd.Process.Signal(os.Interrupt)
	if stdout, stderr, code := hp.wait(); code != 0 || !strings.Contains(stdout, "hp statistics ---") {
		t.Errorf("exit %d, stderr %q; want exit 0 and a summary", code, stderr)
	}
}

func TestContinueWithoutSuspend(t *testing.T) {
	t.Parallel()
	hp := startHP(t, nil)
	_ = hp.cmd.Process.Signal(syscall.SIGCONT)
	time.Sleep(50 * time.Millisecond)
	_ = hp.cmd.Process.Signal(os.Interrupt)
	stdout, stderr, code := hp.wait()
	if code != 0 || stderr != "" || !strings.Contains(stdout, "hp statistics ---") {
		t.Errorf("exit %d, stderr %q; want exit 0 and a summary", code, stderr)
	}
}

// One request, then the signals, then Ctrl+C: what is on the screen after a
// resume and at the end.
func TestGolden_Signals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		attr *syscall.SysProcAttr
		sig  syscall.Signal
	}{
		{"interrupt", nil, 0},
		{"continue", nil, syscall.SIGCONT},
		{"suspend-resume", &syscall.SysProcAttr{Setpgid: true}, syscall.SIGTSTP},
		{"suspend-session-leader", &syscall.SysProcAttr{Setsid: true}, syscall.SIGTSTP},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			hp := startHP(t, tc.attr, "-i", "1h", "--legend", "-q=false")
			pid := hp.cmd.Process.Pid
			if tc.sig != 0 {
				_ = syscall.Kill(pid, tc.sig)
				time.Sleep(300 * time.Millisecond)
			}
			if tc.name == "suspend-resume" {
				_ = syscall.Kill(pid, syscall.SIGCONT)
				time.Sleep(300 * time.Millisecond)
			}
			_ = hp.cmd.Process.Signal(os.Interrupt)
			stdout, stderr, code := hp.wait()
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			checkGolden(t, tc.name, masked(stdout))
		})
	}
}

// Through a pipe: Ctrl-Z, fg and Ctrl+C work as well, and write nothing.
func TestSignals_Plain(t *testing.T) {
	t.Parallel()
	hp := &runningHP{cmd: hpCommand(nil, "-1", "-i", "1h", closedPort(t)), ended: func() {}}
	hp.out.drawn = make(chan struct{})
	hp.cmd.Stdout, hp.cmd.Stderr = &hp.out, &hp.errOut
	hp.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	hp.start(t)
	for _, sig := range []syscall.Signal{syscall.SIGTSTP, syscall.SIGCONT, syscall.SIGINT} {
		_ = syscall.Kill(hp.cmd.Process.Pid, sig)
		time.Sleep(300 * time.Millisecond)
	}
	stdout, stderr, code := hp.wait()
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	checkGolden(t, "plain-signals", masked(stdout))
}

// Ctrl+C at any moment, and a stop in the middle: whole lines, the summary last.
func TestSignals_JSON(t *testing.T) {
	for i := range 10 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			hp := &runningHP{cmd: hpCommand(nil, "--json", "-1", "-i", "10ms", closedPort(t)), ended: func() {}}
			hp.cmd.Stdout, hp.cmd.Stderr = &hp.out, &hp.errOut
			hp.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			hp.out.drawn = make(chan struct{})
			hp.start(t)
			time.Sleep(time.Duration(i) * 7 * time.Millisecond)
			if i%2 == 1 {
				_ = hp.cmd.Process.Signal(syscall.SIGTSTP)
				time.Sleep(50 * time.Millisecond)
				_ = hp.cmd.Process.Signal(syscall.SIGCONT)
			}
			_ = hp.cmd.Process.Signal(os.Interrupt)
			stdout, stderr, code := hp.wait()
			if code != 0 {
				t.Fatalf("exit %d, stderr:\n%s", code, stderr)
			}
			if requests, _ := readJSON(t, stdout); len(requests) == 0 {
				t.Error("no request lines")
			}
		})
	}
}

// Ctrl+C ends a run like its last request does, so --max-loss counts.
func TestInterrupt_MaxLoss(t *testing.T) {
	t.Parallel()
	for limit, want := range map[string]int{"99": 3, "100": 0} {
		hp := startHP(t, nil, "--max-loss", limit)
		_ = hp.cmd.Process.Signal(os.Interrupt)
		stdout, stderr, code := hp.wait()
		if code != want || !strings.Contains(stdout, "100% loss") {
			t.Errorf("--max-loss %s: exit %d, stderr %q, output %q; want exit %d and the summary", limit, code, stderr, stdout, want)
		}
	}
}
