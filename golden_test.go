package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The files in testdata/golden hold what hp writes, byte for byte, with \e for
// the escape character. Only what differs from run to run is masked. After a
// change of the output that is meant, write them again and read the diff:
//
//	HP_UPDATE_GOLDEN=1 go test -run Golden .
func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	got = strings.ReplaceAll(got, "\033", `\e`)
	path := filepath.Join("testdata", "golden", name+".txt")
	if os.Getenv("HP_UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the output differs from %s; got:\n%s\nwant:\n%s", path, got, want)
	}
}

var masks = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`HittyPing \(v[^)]+\)`), "HittyPing (vX)"},
	{regexp.MustCompile(`(localhost|127\.0\.0\.1):\d{2,}`), "$1:PORT"},
	{regexp.MustCompile(`\[\x1b\[0m[0-9a-f.:]+\x1b\[90m\]`), "[\x1b[0mIP\x1b[90m]"},
	{regexp.MustCompile(`(lost;\x1b\[0m )\d+/(\x1b\[1m)\d+(\x1b\[0m/)\d+(\x1b\[90mms; last:\x1b\[0m \x1b\[1m)\d+`), "${1}N/${2}N${3}N${4}N"},
	{regexp.MustCompile(`(min/avg/max = )\d+/\d+/\d+`), "${1}N/N/N"},
	{regexp.MustCompile(`(?m)^  (\w{3} \d\d )?\d\d:\d\d:\d\d  `), "  HH:MM:SS  "},
	{regexp.MustCompile(` +\d+s \(`), " Ns ("},
	// Without colors:
	{regexp.MustCompile(` \[[0-9a-f.:]+\] \(`), " [IP] ("},
	{regexp.MustCompile(`(?m)^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d  `), "DATE HH:MM:SS  "},
	{regexp.MustCompile(`(?m)^(DATE HH:MM:SS  )\d+ ms$`), "${1}N ms"},
}

func masked(s string) string {
	for _, m := range masks {
		s = m.re.ReplaceAllString(s, m.to)
	}
	return s
}

// sameColor puts every answer in the lowest green block, however slow the machine is.
var sameColor = []string{"-m", "30000", "-g", "40000", "-y", "50000"}

func TestGolden_Runs(t *testing.T) {
	t.Parallel()
	const lost = "127.0.0.1:1"
	plain, _ := startTCP(t, "plain", nil)
	up := "localhost" + portOf(plain)
	for _, tc := range []struct{ name, args string }{
		{"lost", "-1 -c 5 -i 10ms " + lost},
		{"lost-braille-legend", "-1 -c 5 -i 10ms -b --legend " + lost},
		{"lost-braille-dots", "-1 -c 5 -i 10ms -b --fail-style dots --legend " + lost},
		{"lost-legend-thresholds", "-1 -c 1 --legend -g 50 -y 90 " + lost},
		{"lost-https", "-c 1 " + lost},
		{"lost-quiet-wraps", "-1 -q -c 100 -i 10ms " + lost},
		{"lost-silent", "-1 -Q -c 2 -i 10ms " + lost},
		{"lost-noheader", "-1 --noheader --legend -c 1 " + lost},
		{"up", "-1 -c 3 -i 10ms " + strings.Join(sameColor, " ") + " " + up},
		{"up-braille", "-1 -b -c 3 -i 10ms " + strings.Join(sameColor, " ") + " http://" + up},
		{"downgrade", "-D -c 5 -i 800ms " + strings.Join(sameColor, " ") + " " + up},
		{"downgrade-quiet", "-D -q -c 5 -i 800ms " + strings.Join(sameColor, " ") + " " + up},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runHPInTerminal(t, nil, strings.Fields(tc.args)...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			checkGolden(t, tc.name, masked(stdout))
		})
	}
}

// Every way to refuse a command line: the exit code and the line on stderr.
func TestGolden_Refusals(t *testing.T) {
	t.Parallel()
	var all strings.Builder
	for _, tc := range []struct{ env, args string }{
		{"", "--nope"},
		{"", "-c ten a"},
		{"", "-c -1 -i 0 a b"},
		{"", "-i 1ms a"},
		{"HP_GREEN=fast HP_FAIL_STYLE=red", "a b"},
		{"HP_FAIL_STYLE=red", "a b"},
		{"", "--fail-style red a"},
		{"", "-1 -2 a b"},
		{"", "-1 a.test b.test https://A.test"},
		{"HTTPS_PROXY=http://127.0.0.1:1 NO_PROXY=a.test", "-3 a.test b.test"},
		{"HTTPS_PROXY=http://127.0.0.1:1", "-1 -2 -3 a"},
		{"HTTPS_PROXY=http://127.0.0.1:1", "-3 a.test"},
		{"HTTPS_PROXY=http://127.0.0.1:1", "-3 https://a.test:8443"},
		{"", "--version --skill"},
		{"", "''"}, // an empty argument, as from an empty variable in a script
	} {
		args := strings.Fields(tc.args)
		if tc.args == "''" {
			args = []string{""}
		}
		stdout, stderr, code := runHP(t, strings.Fields(tc.env), args...)
		if code == 2 { // the usage text and the error: only the last line
			lines := strings.Split(strings.TrimSpace(stderr), "\n")
			stderr = lines[len(lines)-1] + "\n"
		}
		stdout = strings.ReplaceAll(stdout, version, "X")
		_, _ = fmt.Fprintf(&all, "$ %s\nexit %d\nstdout: %q\nstderr: %q\n\n", strings.TrimSpace(tc.env+" hp "+tc.args), code, stdout, stderr)
	}
	checkGolden(t, "refusals", all.String())
}

// scripts are drawn by the test binary in a process of its own, because the
// width comes from file descriptor 1.
var scripts = map[string]func(){
	"script-block":   func() { drawScript(false, 100) },
	"script-braille": func() { drawScript(true, 201) },
}

// drawScript draws n results with fixed latencies, losses and times, and the summary.
func drawScript(braille bool, n int) {
	s := &stats{min: time.Hour, braille: braille}
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range n {
		r := result{sentAt: at.Add(time.Duration(i) * 40 * time.Second), rtt: time.Duration(i*37%900) * time.Millisecond}
		if i%9 > 6 {
			r = result{sentAt: r.sentAt, err: errors.New("lost")}
		}
		recordResult(s, r)
		addCell(s, r)
		printDisplay(s)
	}
	redrawDisplay(s)
	flushPending(s)
	printDisplay(s)
	closePeriods(s)
	fmt.Println() // from the bar to the stats line
	printFinal("example.com", s)
}

func TestGolden_Scripts(t *testing.T) {
	t.Parallel()
	for name := range scripts {
		if !strings.HasPrefix(name, "script-") {
			continue // a test of its own
		}
		stdout, stderr, code := runHPInTerminal(t, []string{"HP_TEST_SCRIPT=" + name, "TZ=UTC"})
		if code != 0 || stderr != "" {
			t.Errorf("exit %d, stderr %q", code, stderr)
		}
		checkGolden(t, name, stdout)
	}
}
