package main

import (
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

// captureStdout returns what f prints.
func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	text := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		text <- string(b)
	}()
	f()
	_ = w.Close()
	return <-text
}

// timelineRows are the lines after "timeline:" in a summary of n periods of
// 3 s each, UP and DOWN by turns.
func timelineRows(t *testing.T, n int) []string {
	t.Helper()
	s := &stats{min: time.Hour, failures: 1}
	start := time.Now().Add(-time.Duration(n) * 3 * time.Second)
	for i := range n {
		s.periods = append(s.periods, period{up: i%2 == 0, start: start.Add(time.Duration(i) * 3 * time.Second), count: 3})
	}
	out := ansiEscape.ReplaceAllString(captureStdout(t, func() { printFinal("host", s) }), "")
	_, rows, _ := strings.Cut(out, "timeline:\n")
	return strings.Split(strings.TrimSuffix(rows, "\n"), "\n")
}

func TestTimeline_EveryPeriodUpTo20(t *testing.T) {
	rows := timelineRows(t, 20)
	if len(rows) != 20 {
		t.Fatalf("%d rows; want 20:\n%s", len(rows), strings.Join(rows, "\n"))
	}
	checkRows(t, rows)
}

func TestTimeline_FirstAndLastFiveOver20(t *testing.T) {
	rows := timelineRows(t, 30)
	if len(rows) != 11 || rows[5] != "  ... 20 more ..." {
		t.Fatalf("want 5 rows, \"... 20 more ...\", 5 rows; got:\n%s", strings.Join(rows, "\n"))
	}
	checkRows(t, append(rows[:5:5], rows[6:]...))
}

// checkRows wants 3 s for every row but the last one, which is still running.
func checkRows(t *testing.T, rows []string) {
	t.Helper()
	last := len(rows) - 1
	for i, row := range rows[:last] {
		if !strings.Contains(row, " 3s (3 ") {
			t.Errorf("row %d is %q; want a period of 3s", i+1, row)
		}
	}
	if !strings.HasSuffix(rows[last], "← active") {
		t.Errorf("last row is %q; want it active", rows[last])
	}
}
