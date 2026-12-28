package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMaxLoss(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		lost  int // of 4 requests
		flags string
		code  int
	}{
		{1, "--max-loss 25", 0}, // at the limit
		{1, "--max-loss 24.9", 3},
		{1, "--max-loss 0", 3},
		{0, "--max-loss 0", 0},
		{4, "--max-loss 99", 3},
		{4, "--max-loss 100", 0},
		{4, "", 0}, // without the flag any loss is fine
		{1, "--max-loss 24 -Q", 3},
		{1, "--max-loss 24 --json", 3},
	} {
		t.Run(fmt.Sprintf("%d lost %s", tc.lost, tc.flags), func(t *testing.T) {
			t.Parallel()
			var n atomic.Int32
			addr, _ := startTCP(t, "plain", func(http.ResponseWriter, *http.Request) {
				if int(n.Add(1)) <= tc.lost {
					panic(http.ErrAbortHandler)
				}
			})
			args := append(strings.Fields(tc.flags), "-1", "-c", "4", "-i", "10ms", addr)
			for name, run := range map[string]func(*testing.T, []string, ...string) (string, string, int){"pipe": runHP, "terminal": runHPInTerminal} {
				t.Run(name, func(t *testing.T) {
					n.Store(0)
					stdout, stderr, code := run(t, nil, args...)
					if code != tc.code || stderr != "" {
						t.Errorf("exit %d, stderr %q; want exit %d. Output:\n%s", code, stderr, tc.code, stdout)
					}
				})
			}
		})
	}
}

// At the limit is not above it, for every percentage that a number of losses in
// 1000 can be. Computed another way (0.29*100, say), some of these are off.
func TestLossPercent_ExactAtTheLimit(t *testing.T) {
	for lost := range 1001 {
		var limit float64
		if _, err := fmt.Sscan(fmt.Sprintf("%d.%d", lost/10, lost%10), &limit); err != nil {
			t.Fatal(err)
		}
		if got := (&stats{count: 1000 - lost, failures: lost}).lossPercent(); got != limit {
			t.Errorf("%d of 1000 is %v%%; want %v%%", lost, got, limit)
		}
	}
	if got := (&stats{}).lossPercent(); got != 0 {
		t.Errorf("no results: %v%%; want 0", got)
	}
}
