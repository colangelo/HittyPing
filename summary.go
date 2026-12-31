package main

import (
	"fmt"
	"time"
)

func fmtDuration(d time.Duration) string {
	d = d.Truncate(time.Second)
	h := int(d.Hours())
	m := int(d.Minutes()) % 60
	sec := int(d.Seconds()) % 60
	if h > 0 {
		return fmt.Sprintf("%dh%02dm", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%dm%02ds", m, sec)
	}
	return fmt.Sprintf("%ds", sec)
}

func printFinal(url string, s *stats) {
	total := s.count + s.failures
	var lossPct int
	if total > 0 {
		lossPct = s.failures * 100 / total
	}

	var avg time.Duration
	if s.count > 0 {
		avg = s.total / time.Duration(s.count)
	}

	minMs := s.min.Milliseconds()
	if s.min == time.Hour {
		minMs = 0
	}

	stdout.printf("\n%s--- %s hp statistics ---%s\n", gray, url, reset)
	stdout.printf("%d requests, %d ok, %d failed, %d%% loss\n", total, s.count, s.failures, lossPct)
	if s.count > 0 {
		stdout.printf("round-trip min/avg/max = %d/%d/%d ms\n", minMs, avg.Milliseconds(), s.max.Milliseconds())
		if s.showTiming {
			stdout.println(s.timing.average(s.count))
		}
	}

	if s.failures > 0 {
		stdout.printf("%stimeline:%s\n", gray, reset)
		printPeriods(s)
	}
}

// printTable is the summary of several targets.
func printTable(ws []*watch) {
	width := 0
	for _, w := range ws {
		width = max(width, textWidth(w.target.name()))
	}
	stdout.printf("\n%s--- %s, hp statistics ---%s\n", gray, numbered(len(ws), "target"), reset)
	stdout.printf("%s%*s  requests  lost  loss  min/avg/max ms%s\n", gray, width, "", reset)
	for _, w := range ws {
		s, times := w.stats, "-"
		total := s.count + s.failures
		if s.count > 0 {
			avg := s.total / time.Duration(s.count)
			times = fmt.Sprintf("%d/%d/%d", s.min.Milliseconds(), avg.Milliseconds(), s.max.Milliseconds())
		}
		stdout.printf("%s  %8d  %4d  %3d%%  %s\n", padded(w.target.name(), width), total, s.failures, s.failures*100/max(total, 1), times)
	}
	if ws[0].stats.showTiming {
		stdout.println()
		for _, w := range ws {
			if w.stats.count > 0 {
				stdout.printf("%s  %s\n", padded(w.target.name(), width), w.stats.timing.average(w.stats.count))
			}
		}
	}
	for _, w := range ws {
		if w.stats.failures > 0 {
			stdout.printf("\n%s%s timeline:%s\n", gray, w.target.name(), reset)
			printPeriods(w.stats)
		}
	}
}

// printPeriods prints the times when a target was up and down.
func printPeriods(s *stats) {
	// Over 20 periods, show the first and the last 5.
	const ends = 5
	hidden := 0
	if len(s.periods) > 20 {
		hidden = len(s.periods) - 2*ends
	}
	now := time.Now()
	// include date if session spans multiple calendar days
	tsFmt := "15:04:05"
	if s.periods[0].start.Format("2006-01-02") != now.Format("2006-01-02") {
		tsFmt = "Jan 02 15:04:05"
	}
	for i, p := range s.periods {
		if i >= ends && i < ends+hidden {
			if i == ends {
				stdout.printf("  %s... %d more ...%s\n", gray, hidden, reset)
			}
			continue
		}
		ts := p.start.Format(tsFmt)
		var label, color, detail string
		if p.up {
			label = "UP  "
			color = green
			detail = fmt.Sprintf("(%d ok)", p.count)
		} else {
			label = "DOWN"
			color = red
			detail = fmt.Sprintf("(%d lost)", p.count)
		}
		if i == len(s.periods)-1 {
			stdout.printf("  %s  %s%s%s  %s← active%s\n", ts, color, label, reset, gray, reset)
		} else {
			end := s.periods[i+1].start
			dur := fmtDuration(end.Sub(p.start))
			stdout.printf("  %s  %s%s%s  %6s %s\n", ts, color, label, reset, dur, detail)
		}
	}
}
