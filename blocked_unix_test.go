//go:build unix

package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// fill writes to f until it takes no more, so that the next write of hp blocks.
func fill(t *testing.T, f *os.File) {
	t.Helper()
	fd := int(f.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		t.Fatal(err)
	}
	// A full terminal of Linux can have room again a moment later, when the kernel has
	// moved what is in it on to the side of the reader. So it must stay full.
	for full := 0; full < 10; time.Sleep(5 * time.Millisecond) {
		full++
		for _, size := range []int{1024, 1} {
			for {
				_, err := unix.Write(fd, make([]byte, size))
				if errors.Is(err, unix.EAGAIN) {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				full = 0
			}
		}
	}
	// hp gets the same open file, and must block in it.
	if err := unix.SetNonblock(fd, false); err != nil {
		t.Fatal(err)
	}
}

// shellHP is hp in the foreground of a shell. When hp itself leads the session and
// its output is blocked, macOS holds even a killed hp until the terminal is read.
type shellHP struct {
	pid    int
	status chan string // of hp, as the shell sees it
}

// startBlocked starts hp with stdout, which is full, and returns once hp handles
// signals and is blocked, or about to be. In a terminal that is so when the echo
// is off.
func startBlocked(t *testing.T, stdout *os.File, terminal bool) *shellHP {
	t.Helper()
	addr, got := startTCP(t, "plain", nil)
	fill(t, stdout)
	hp := startUnderShell(t, stdout, terminal, "-1", "-q", "-i", "10ms", addr)
	blocked := func() bool {
		if terminal {
			return !echoes(t, stdout)
		}
		return got.conns.Load() > 0 // the write of its result blocks
	}
	for deadline := time.Now().Add(15 * time.Second); !blocked(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("hp did not start in 15 s")
		}
	}
	return hp
}

// startUnderShell starts hp with stdout, and with it as stdin when it is a terminal.
func startUnderShell(t *testing.T, stdout *os.File, terminal bool, args ...string) *shellHP {
	t.Helper()
	cmd := hpCommand(nil, args...)
	// The shell stays until the end of the test: with it goes the terminal.
	const script = `sh -c 'echo $$ >&2; exec "$@"' sh "$@"; echo status $? >&2; exec sleep 60 2>&-`
	cmd.Path, cmd.Args = "/bin/sh", append([]string{"sh", "-c", script, "sh"}, cmd.Args...)
	cmd.Stdout = stdout
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if terminal {
		cmd.Stdin, cmd.SysProcAttr.Setctty = stdout, true
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	hp := &shellHP{status: make(chan string, 1)}
	if _, err := fmt.Fscan(stderr, &hp.pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Kill(hp.pid, syscall.SIGKILL); _ = cmd.Process.Kill() })
	go func() {
		for lines := bufio.NewScanner(stderr); lines.Scan(); {
			if status, ok := strings.CutPrefix(lines.Text(), "status "); ok {
				hp.status <- status
			}
		}
		_ = cmd.Wait()
	}()
	return hp
}

func (hp *shellHP) signal(s syscall.Signal) { _ = syscall.Kill(hp.pid, s) }

// endsWithin returns the exit status of hp, or "" when it does not end in time.
func (hp *shellHP) endsWithin(d time.Duration) string {
	select {
	case status := <-hp.status:
		return status
	case <-time.After(d):
		return ""
	}
}

// echoes reports whether the terminal shows what is typed.
func echoes(t *testing.T, tty *os.File) bool {
	t.Helper()
	cmd := exec.Command("stty", "-a")
	cmd.Stdin = tty
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(" "+strings.ReplaceAll(string(out), "\n", " "), " echo ")
}

// openStdout opens a pipe or a pseudo terminal for hp.
func openStdout(t *testing.T, terminal bool) (ours, theirs *os.File) {
	t.Helper()
	if terminal {
		ours, theirs = openPTY(t, 80)
	} else {
		var err error
		if ours, theirs, err = os.Pipe(); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = ours.Close(); _ = theirs.Close() })
	return ours, theirs
}

// When the reader of the output has stopped, hp is blocked in a write and cannot
// serve a signal. A second Ctrl+C ends it (#36), and so does one of the others. The
// terminal is given back.
func TestInterrupt_Blocked(t *testing.T) {
	t.Parallel()
	for _, terminal := range []bool{false, true} {
		for sig, want := range map[syscall.Signal]string{syscall.SIGINT: "130", syscall.SIGTERM: "143", syscall.SIGHUP: "129", syscall.SIGQUIT: "2"} {
			t.Run(fmt.Sprintf("terminal %v, %v", terminal, sig), func(t *testing.T) {
				t.Parallel()
				_, theirs := openStdout(t, terminal)
				hp := startBlocked(t, theirs, terminal)
				hp.signal(sig)
				if sig == syscall.SIGINT {
					if status := hp.endsWithin(300 * time.Millisecond); status != "" {
						t.Fatalf("hp was not blocked: status %s", status)
					}
					hp.signal(sig)
				}
				if status := hp.endsWithin(10 * time.Second); status != want {
					t.Errorf("status %q; want %s", status, want)
				}
				if terminal && !echoes(t, theirs) {
					t.Error("the terminal does not echo")
				}
			})
		}
	}
}

// Two quick Ctrl+C on a run that is not blocked are as one.
func TestInterrupt_TwiceInARow(t *testing.T) {
	t.Parallel()
	for i := range 10 {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			hp := startHP(t, nil)
			_ = hp.cmd.Process.Signal(os.Interrupt)
			time.Sleep(time.Duration(i) * time.Millisecond)
			_ = hp.cmd.Process.Signal(os.Interrupt)
			stdout, stderr, code := hp.wait()
			if code != 0 || strings.Count(stdout, "hp statistics ---") != 1 || !strings.Contains(stdout, "active") {
				t.Errorf("exit %d, stderr %q, output:\n%s\nwant 0 and one whole summary", code, stderr, stdout)
			}
		})
	}
}
