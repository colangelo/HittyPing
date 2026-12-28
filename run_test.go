package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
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
			os.Exit(0)
		}
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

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

// runHP runs hp to its end, with pipes, and returns its output and exit code.
func runHP(t *testing.T, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := hpCommand(env, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	runToEnd(t, cmd)
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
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
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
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
