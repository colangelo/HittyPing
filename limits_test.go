package main

import (
	"strings"
	"testing"
)

// Every numeric flag and HP_* variable, through hp itself. A bad value ends hp
// before it draws or sends anything.
func TestNumbers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		args string
		env  string
		want string // in the error line; "" means that hp runs
	}{
		{args: "--count=-1", want: "-c/--count"},
		{args: "--count=1"},

		{args: "-i 0", want: "-i/--interval must be at least 10ms, got 0s"},
		{args: "-i -1s", want: "-i/--interval"},
		{args: "-i 9999us", want: "-i/--interval"},
		{args: "-i 10ms"},

		{args: "-j -1ms", want: "-j/--jitter"},
		{args: "-j 0"},
		{args: "-j 1ms"},

		{args: "-t -1s", want: "-t/--timeout"},
		{args: "-t 0", want: "-t/--timeout"},
		{args: "-t 1ms"},

		{args: "--max-loss -1", want: "--max-loss must be a percentage from 0 to 100, got -1"},
		{args: "--max-loss 100.5", want: "--max-loss"},
		{args: "--max-loss NaN", want: "--max-loss"},
		{args: "--max-loss 100"}, // all may be lost

		{args: "-m -1", want: "-m/--min"},
		{args: "-g -1", want: "-g/--green"},
		{args: "-y -1", want: "-y/--yellow"},
		{args: "-m 0 -g 0 -y 0"},
		{args: "-m 5 -g 50 -y 100"},

		{env: "HP_MIN=-1", want: "HP_MIN"},
		{env: "HP_GREEN=-1", want: "HP_GREEN"},
		{env: "HP_YELLOW=-1", want: "HP_YELLOW"},
		{env: "HP_GREEN=fast", want: `HP_GREEN must be a whole number of ms, 0 or more, got "fast"`},
		{env: "HP_GREEN=1.5", want: "HP_GREEN"},
		{env: "HP_MIN=0"},
		{env: "HP_GREEN=50"},
		{env: "HP_YELLOW="},
		{env: "HP_GREEN=fast", args: "-g 50"}, // the flag wins, the variable is not read
	}
	for _, tc := range tests {
		t.Run(strings.TrimSpace(tc.env+" "+tc.args), func(t *testing.T) {
			args := append([]string{"-1", "-c", "1"}, strings.Fields(tc.args)...)
			stdout, stderr, code := runHP(t, []string{tc.env}, append(args, "127.0.0.1:1")...)
			if tc.want == "" {
				if code != 0 || !strings.Contains(stdout, "1 requests") {
					t.Errorf("exit %d, stderr %q; want a run of one request", code, stderr)
				}
				return
			}
			if code != 1 || stdout != "" {
				t.Errorf("exit %d, stdout %q; want exit 1 before any output", code, stdout)
			}
			if !strings.HasPrefix(stderr, "Error: ") || !strings.Contains(stderr, tc.want) || strings.Count(stderr, "\n") != 1 {
				t.Errorf("stderr %q; want one line with %q", stderr, tc.want)
			}
		})
	}
}

func TestThreshold_FlagThenEnvThenDefault(t *testing.T) {
	for _, tc := range []struct {
		flag int64
		env  string
		want int64
	}{
		{70, "50", 70},
		{0, "50", 50},
		{0, "0", 0},
		{0, "", 150},
	} {
		t.Setenv("HP_GREEN", tc.env)
		if got, err := threshold("-g", tc.flag, "HP_GREEN", 150); got != tc.want || err != nil {
			t.Errorf("flag %d, env %q: %d, %v; want %d", tc.flag, tc.env, got, err, tc.want)
		}
	}
}
