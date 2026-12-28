package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain runs hp itself when a test starts the test binary as hp (see
// hpCommand). hp is then built like the tests, with -race when they are.
func TestMain(m *testing.M) {
	if os.Getenv("HP_TEST_RUN_MAIN") == "1" {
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

// runHP runs hp to its end and returns its output and exit code.
func runHP(t *testing.T, env []string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := hpCommand(env, args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	var exit *exec.ExitError
	if err := cmd.Run(); err != nil && !errors.As(err, &exit) {
		t.Fatalf("cannot run hp: %v", err)
	}
	return out.String(), errOut.String(), cmd.ProcessState.ExitCode()
}
