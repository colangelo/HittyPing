//go:build unix

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// copied is what came out of a pipe or a terminal so far.
type copied struct {
	mu  sync.Mutex
	out strings.Builder
}

func copyFrom(f *os.File) *copied {
	c := &copied{}
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := f.Read(buf)
			c.mu.Lock()
			c.out.Write(buf[:n])
			c.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return c
}

func (c *copied) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

// waitFor returns once text is there.
func (c *copied) waitFor(t *testing.T, text string) {
	t.Helper()
	for deadline := time.Now().Add(15 * time.Second); !strings.Contains(c.String(), text); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("no %q in 15 s, output: %q", text, c)
		}
	}
}

// SIGTERM and SIGHUP end a run with its summary, SIGQUIT without. The terminal is
// given back, and the shell sees the signal (#35).
func TestSignals_End(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		sig     syscall.Signal
		status  string
		summary bool
	}{{syscall.SIGTERM, "143", true}, {syscall.SIGHUP, "129", true}, {syscall.SIGQUIT, "2", false}} {
		for _, args := range []string{"127.0.0.1:1", "127.0.0.1:1 127.0.0.1:2", "| 127.0.0.1:1", "| --json 127.0.0.1:1"} {
			t.Run(fmt.Sprintf("%v %s", tc.sig, args), func(t *testing.T) {
				t.Parallel()
				args, pipe := strings.CutPrefix(args, "| ")
				ours, theirs := openStdout(t, !pipe)
				out := copyFrom(ours)
				hp := startUnderShell(t, theirs, !pipe, append([]string{"-1", "-i", "20ms", "--max-loss", "0"}, strings.Fields(args)...)...)
				lost := "lost"
				if strings.Contains(args, "json") {
					lost = `"error"`
				}
				out.waitFor(t, lost)
				hp.signal(tc.sig)
				if status := hp.endsWithin(10 * time.Second); status != tc.status {
					t.Errorf("status %q; want %s", status, tc.status)
				}
				if tc.summary {
					out.waitFor(t, map[bool]string{true: `"type":"summary"`, false: "statistics ---"}[lost == `"error"`])
				}
				if !pipe {
					out.waitFor(t, defaultCur)
					if !echoes(t, theirs) {
						t.Error("the terminal does not echo")
					}
				}
				if !tc.summary && strings.Contains(out.String(), "statistics") {
					t.Errorf("a summary: %q", out)
				}
			})
		}
	}
}

// nohup starts a program with SIGHUP ignored, and that must stay so.
func TestSignals_Nohup(t *testing.T) {
	t.Parallel()
	hp := &runningHP{cmd: hpCommand(nil, "-1", "-i", "10ms", closedPort(t)), ended: func() {}}
	hp.out.drawn = make(chan struct{})
	hp.cmd.Path, hp.cmd.Args = "/bin/sh", append([]string{"sh", "-c", `trap "" HUP; exec "$@"`, "sh"}, hp.cmd.Args...)
	hp.cmd.Stdout, hp.cmd.Stderr = &hp.out, &hp.errOut
	hp.start(t)
	_ = hp.cmd.Process.Signal(syscall.SIGHUP)
	time.Sleep(300 * time.Millisecond)
	_ = hp.cmd.Process.Signal(syscall.SIGINT)
	if stdout, stderr, code := hp.wait(); code != 0 || !strings.Contains(stdout, "statistics ---") {
		t.Errorf("exit %d, stderr %q; want hp to go on after SIGHUP, and then the summary of Ctrl+C", code, stderr)
	}
}

// While hp is suspended, the terminal is the shell's. A signal that ends hp then
// (kill %1 sends it, and SIGCONT) changes nothing there and writes nothing.
func TestSignals_EndWhileSuspended(t *testing.T) {
	t.Parallel()
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(fmt.Sprint(sig), func(t *testing.T) {
			t.Parallel()
			ours, theirs := openStdout(t, true)
			out := copyFrom(ours)
			cmd := hpCommand(nil, "-1", "-i", "10ms", "127.0.0.1:1")
			cmd.Stdin, cmd.Stdout = theirs, theirs
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill() })
			out.waitFor(t, "lost")
			pid := cmd.Process.Pid
			_ = syscall.Kill(pid, syscall.SIGTSTP)
			var ws syscall.WaitStatus
			for deadline := time.Now().Add(5 * time.Second); ws&0xff != 0x7f; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("Ctrl-Z did not stop hp")
				}
				if _, err := syscall.Wait4(pid, &ws, syscall.WUNTRACED|syscall.WNOHANG, nil); err != nil {
					t.Fatal(err)
				}
			}
			out.waitFor(t, defaultCur)
			before := out.String()
			// The shell or its next program has settings of its own.
			stty := exec.Command("stty", "-echo")
			stty.Stdin = theirs
			if err := stty.Run(); err != nil {
				t.Fatal(err)
			}

			_ = syscall.Kill(pid, sig)
			_ = syscall.Kill(pid, syscall.SIGCONT)
			ended := time.AfterFunc(10*time.Second, func() { _ = cmd.Process.Kill() })
			defer ended.Stop()
			_ = cmd.Wait()
			if ws := cmd.ProcessState.Sys().(syscall.WaitStatus); !ws.Signaled() || ws.Signal() != sig {
				t.Errorf("%v; want the end by %v", cmd.ProcessState, sig)
			}
			if echoes(t, theirs) {
				t.Error("hp changed the settings of the terminal")
			}
			if after := out.String(); after != before {
				t.Errorf("hp wrote %q", after[len(before):])
			}
		})
	}
}
