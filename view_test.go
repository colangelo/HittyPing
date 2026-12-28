package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// colorCodes are the colors and bold, as written in a golden file.
var colorCodes = regexp.MustCompile(`\\e\[\d+m`)

// Through a pipe: one line per request, no escape codes, whatever the flags of
// the bar say.
func TestGolden_Plain(t *testing.T) {
	t.Parallel()
	const lost = "127.0.0.1:1"
	plain, _ := startTCP(t, "plain", nil)
	up := "localhost" + portOf(plain)
	for _, tc := range []struct{ name, args string }{
		{"plain-lost", "-1 -c 3 -i 10ms " + lost},
		{"plain-lost", "-1 -c 3 -i 10ms -b --fail-style dots --legend " + lost},
		{"plain-up", "-1 -c 3 -i 10ms " + up},
		{"plain-quiet", "-1 -q -c 2 -i 10ms " + up},
		{"plain-silent", "-1 -Q -c 2 -i 10ms " + up},
		{"plain-downgrade", "-D -c 5 -i 800ms " + up},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runHP(t, nil, strings.Fields(tc.args)...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			if strings.ContainsAny(stdout, "\033\r") {
				t.Errorf("control characters in %q", stdout)
			}
			checkGolden(t, tc.name, masked(stdout))
		})
	}
}

func TestPlain_IntoAFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "log")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	cmd := hpCommand(nil, "-1", "-c", "3", "-i", "10ms", "127.0.0.1:1")
	cmd.Stdout = file
	runToEnd(t, cmd)
	_ = file.Close()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "plain-lost", masked(string(got)))
}

// NO_COLOR in a terminal: the same bar, on the same places, without colors. A
// lost request is always a "!": without its purple, ⣿ is a slow answer.
func TestGolden_NoColor(t *testing.T) {
	t.Parallel()
	const lost = "127.0.0.1:1"
	for _, tc := range []struct{ name, colored, args string }{
		{"no-color", "lost", "-1 -c 5 -i 10ms " + lost},
		{"no-color-braille-legend", "lost-braille-legend", "-1 -c 5 -i 10ms -b --legend " + lost},
		{"no-color-braille-legend", "lost-braille-legend", "-1 -c 5 -i 10ms -b --fail-style dots --legend " + lost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runHPInTerminal(t, []string{"NO_COLOR=1"}, strings.Fields(tc.args)...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			checkGolden(t, tc.name, masked(stdout))

			// The golden file is the colored one with the colors taken out.
			colored, err := os.ReadFile(filepath.Join("testdata", "golden", tc.colored+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			want := colorCodes.ReplaceAllString(string(colored), "")
			want = strings.ReplaceAll(want, "N/N/Nms; last: Nms", "0/0/0ms; last: 0ms")
			if got := strings.ReplaceAll(masked(stdout), "\033", `\e`); got != want {
				t.Errorf("not the colored output without its colors; got:\n%s\nwant:\n%s", got, want)
			}
		})
	}

	// An empty NO_COLOR counts as not set, as no-color.org says.
	stdout, _, _ := runHPInTerminal(t, []string{"NO_COLOR="}, strings.Fields("-1 -c 5 -i 10ms "+lost)...)
	checkGolden(t, "lost", masked(stdout))
}
