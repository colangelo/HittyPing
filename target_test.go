package main

import (
	"strings"
	"testing"
)

func TestSecondTargetIsAnError(t *testing.T) {
	stdout, stderr, code := runHP(t, nil, "-1", "-c", "1", "127.0.0.1:1", "-q", "no-such-host.invalid")
	if code != 1 || stdout != "" {
		t.Errorf("exit %d, stdout %q; want exit 1 before any output", code, stdout)
	}
	if want := "Error: hp watches one target at a time, got 2: 127.0.0.1:1 no-such-host.invalid\n"; stderr != want {
		t.Errorf("stderr %q; want %q", stderr, want)
	}

	stdout, stderr, code = runHP(t, nil, "-1", "-c", "1", "-q", "127.0.0.1:1")
	if code != 0 || !strings.Contains(stdout, "1 requests") {
		t.Errorf("one target: exit %d, stderr %q; want a run of one request", code, stderr)
	}
}
