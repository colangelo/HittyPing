package main

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
)

// TestMain runs hp itself when a test starts the test binary as hp (see
// hpCommand). hp is then built like the tests, with -race when they are.
func TestMain(m *testing.M) {
	if os.Getenv("HP_TEST_RUN_MAIN") == "1" {
		if draw := scripts[os.Getenv("HP_TEST_SCRIPT")]; draw != nil {
			draw()
		} else {
			main()
		}
		outputRead()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// outputRead waits until the test has read what is in the terminal: macOS throws
// it away when hp ends.
var outputRead = func() {}

// hpCommand returns a command that runs hp with args. env entries ("K=V") are
// added to an environment without proxy and HP_* variables.
func hpCommand(env []string, args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	for _, kv := range os.Environ() {
		k := strings.ToUpper(strings.SplitN(kv, "=", 2)[0])
		if strings.HasPrefix(k, "HP_") || strings.HasSuffix(k, "_PROXY") {
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	// The race detector sleeps 1 s at exit unless told otherwise.
	cmd.Env = append(append(cmd.Env, "HP_TEST_RUN_MAIN=1", "GORACE=atexit_sleep_ms=10"), env...)
	return cmd
}

var coverNoise = regexp.MustCompile(`error: coverage meta-data emit failed: .*\n+`)

// stderrOf returns what hp wrote to stderr. With -cover Go may add a line of its
// own: when two processes end in the same microsecond, they use one name for a
// temporary file, and the second does not find it. Nothing is lost, as both
// write the same.
func stderrOf(b *bytes.Buffer) string { return coverNoise.ReplaceAllString(b.String(), "") }

// runHP runs hp to its end, with pipes, and returns its output and exit code.
func runHP(t *testing.T, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := hpCommand(env, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	runToEnd(t, cmd)
	return out.String(), stderrOf(&errOut), cmd.ProcessState.ExitCode()
}

// runHPInTerminal is runHP with a terminal of 80 columns as stdout.
func runHPInTerminal(t *testing.T, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := hpCommand(env, args...)
	cmd.Stderr = &errOut
	ended := terminalStdout(t, cmd, &out)
	runToEnd(t, cmd)
	ended()
	return out.String(), stderrOf(&errOut), cmd.ProcessState.ExitCode()
}

var ptyMu sync.Mutex

// openPTY opens a pseudo terminal of 24 rows. macOS may refuse one for a moment
// when several are opened at once (errno -6, meant for the kernel itself).
func openPTY(t *testing.T, cols int) (ours, theirs *os.File) {
	t.Helper()
	ptyMu.Lock()
	defer ptyMu.Unlock()
	var err error
	for range 20 {
		if ours, theirs, err = pty.Open(); err == nil || errors.Is(err, pty.ErrUnsupported) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if errors.Is(err, pty.ErrUnsupported) {
		t.Skip("no pseudo terminals here")
	}
	if err == nil {
		err = pty.Setsize(theirs, &pty.Winsize{Rows: 24, Cols: uint16(cols)})
	}
	if err != nil {
		t.Fatal(err)
	}
	return ours, theirs
}

// terminalStdout gives cmd a terminal as stdout and copies what comes out to w,
// with the line ends that hp wrote. Call ended after the end of cmd: then w has
// everything.
func terminalStdout(t *testing.T, cmd *exec.Cmd, w io.Writer) (ended func()) {
	t.Helper()
	ours, theirs := openPTY(t, 80)
	t.Cleanup(func() { _ = theirs.Close(); _ = ours.Close() })
	cmd.Stdout = theirs
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 4096)
		for {
			n, err := ours.Read(buf)
			out, _, end := bytes.Cut(buf[:n], []byte{0})
			// The terminal puts a \r before each \n. hp writes none.
			_, _ = w.Write(bytes.ReplaceAll(out, []byte("\r"), nil))
			if end || err != nil {
				return
			}
		}
	}()
	// Our copy stays open, and a 0 byte marks the end: macOS throws away what
	// is not read yet when the last one is closed.
	return func() {
		_, _ = theirs.Write([]byte{0})
		<-done
	}
}

func runToEnd(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatalf("cannot run hp: %v", err)
	}
}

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
	return hp.out.buf.String(), stderrOf(&hp.errOut), hp.cmd.ProcessState.ExitCode()
}

// clockTick is how far a time from time.Now may be off. On Windows it moves in
// steps, unlike clock, which times the requests (#29).
func clockTick() time.Duration {
	if runtime.GOOS == "windows" {
		return 16 * time.Millisecond
	}
	return 0
}
