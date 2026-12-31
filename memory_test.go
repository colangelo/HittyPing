package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	flag "github.com/spf13/pflag"
)

// A run may last for weeks. The live bar keeps one row, whatever came before,
// and that is the row that a redraw shows (after Ctrl-Z).
func TestBar_KeepsOneRow(t *testing.T) {
	for _, braille := range []bool{false, true} {
		t.Run(fmt.Sprintf("braille %v", braille), func(t *testing.T) {
			perRow := getTermWidth() - 1
			perCell := 1
			if braille {
				perCell = 2
			}
			s := &stats{min: time.Hour, braille: braille}
			var row []string // the current row, kept by the test
			captureStdout(t, func() {
				for i := range 200 * perRow {
					r := result{rtt: time.Duration(i*37%900) * time.Millisecond}
					recordResult(s, r)
					addCell(s, r)
					added := s.blocks[s.lastPrinted:]
					if want := (i + 1) % perCell; len(added) != 1-want {
						t.Fatalf("request %d added %d cells", i, len(added))
					}
					row = append(row, added...)
					printDisplay(s)
					if len(row) == perRow {
						row = nil
					}
					if len(s.blocks) != len(row) || cap(s.blocks) > 4*perRow {
						t.Fatalf("%d cells and room for %d after request %d; want %d cells", len(s.blocks), cap(s.blocks), i, len(row))
					}
					if i%101 != 0 {
						continue
					}
					redrawn := captureStdout(t, func() { redrawDisplay(s) })
					if bar, _, _ := strings.Cut(redrawn, "\n"); bar != strings.Join(row, "") {
						t.Fatalf("redraw after request %d shows %q; want %q", i, bar, strings.Join(row, ""))
					}
				}
			})
			if s.count != 200*perRow {
				t.Errorf("%d requests counted; want %d", s.count, 200*perRow)
			}
		})
	}
}

// Lines and --json draw no bar, so they keep no cells.
func TestLinesAndJSON_KeepNoCells(t *testing.T) {
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	for _, v := range []view{&plainView{o: o}, &jsonView{o: o, out: json.NewEncoder(io.Discard)}} {
		m := newMonitor(o, v, &target{host: "a.test", proto: protoHTTPS})
		w := m.watches[0]
		captureStdout(t, func() {
			for range 1000 {
				m.handle(w, result{rtt: time.Millisecond, proto: protoHTTPS})
			}
		})
		if len(w.stats.blocks) != 0 || w.stats.count != 1000 {
			t.Errorf("%T: %d cells after %d requests; want none", v, len(w.stats.blocks), w.stats.count)
		}
	}
}
