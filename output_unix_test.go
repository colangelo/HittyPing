//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// When stdout takes no more, the run ends with one line on stderr and exit code
// 1, so that nobody takes a cut file for a complete one (#34). A file that may
// not grow stands for a full disk.
func TestOutput_CannotBeWritten(t *testing.T) {
	t.Parallel()
	const lost = " -1 -i 10ms 127.0.0.1:1"
	for _, tc := range []struct{ name, args string }{
		{"lines", lost},
		{"JSON", "--json" + lost},
		{"lines of two targets", "127.0.0.1:2" + lost},
		{"JSON of two targets", "--json 127.0.0.1:2" + lost},
		{"no summary", "-Q" + lost},
		{"more lost than allowed", "--max-loss 0" + lost},
		{"only the summary", "-q -c 36" + lost}, // 36 lines of 27 bytes, 972 of 1024
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "out")
			cmd := hpCommand(nil, strings.Fields(tc.args)...)
			cmd.Path = "/bin/bash"
			cmd.Args = append([]string{"bash", "-c", `ulimit -f 1; out=$1; shift; exec "$@" > "$out"`, "bash", path}, cmd.Args...)
			var errOut bytes.Buffer
			cmd.Stderr = &errOut
			// Without the check hp would go on for ever.
			kill := time.AfterFunc(20*time.Second, func() { _ = cmd.Process.Kill() })
			defer kill.Stop()
			runToEnd(t, cmd)

			stderr := stderrOf(&errOut)
			if code := cmd.ProcessState.ExitCode(); code != 1 || !strings.HasPrefix(stderr, "Error: cannot write the output: ") || strings.Count(stderr, "\n") != 1 {
				t.Errorf("exit %d, stderr %q; want 1 and one line", code, stderr)
			}
			if got, err := os.ReadFile(path); err != nil || len(got) != 1024 {
				t.Errorf("%d bytes, %v; want the 1024 that fit", len(got), err)
			}
		})
	}
}
