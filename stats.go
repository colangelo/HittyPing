package main

import "time"

type period struct {
	up    bool
	start time.Time
	count int
}

type stats struct {
	count         int
	failures      int
	total         time.Duration
	min           time.Duration
	max           time.Duration
	last          time.Duration
	timing        timing        // the sum over all answers
	showTiming    bool          // --timing
	blocks        []string      // cells of the current bar row, and those not printed yet
	col           int           // current column position on bar line
	lastPrinted   int           // last block index printed
	braille       bool          // braille mode enabled
	pendingRTT    time.Duration // pending RTT for braille pairing (-1 = failure, 0 = none)
	hasPending    bool          // whether there's a pending RTT
	periods       []period      // completed UP/DOWN periods
	currentPeriod *period       // active period (nil until first request)
}

// lossPercent is 0 when there are no results. The one rounding is that of the
// division, so 7 of 1000 is exactly what "0.7" is as a flag.
func (s *stats) lossPercent() float64 {
	total := s.count + s.failures
	if total == 0 {
		return 0
	}
	return float64(s.failures*100) / float64(total)
}

// recordPeriod counts a request into the UP/DOWN timeline. at is when the
// request was sent, so a period starts when its first request went out.
func recordPeriod(s *stats, up bool, at time.Time) {
	if s.currentPeriod == nil {
		s.currentPeriod = &period{up: up, start: at, count: 1}
		return
	}
	if s.currentPeriod.up == up {
		s.currentPeriod.count++
		return
	}
	// State flipped — close current period and start new one
	s.periods = append(s.periods, *s.currentPeriod)
	s.currentPeriod = &period{up: up, start: at, count: 1}
}

// recordResult adds a finished request to the stats and the timeline.
func recordResult(s *stats, r result) {
	if r.err != nil {
		s.failures++
	} else {
		s.count++
		s.total += r.rtt
		s.last = r.rtt
		s.timing.add(r.timing)
		s.min = min(s.min, r.rtt)
		s.max = max(s.max, r.rtt)
	}
	recordPeriod(s, r.err == nil, r.sentAt)
}

// addCell adds a finished request to the bar. Only the live bar has cells.
func addCell(s *stats, r result) {
	rtt := r.rtt
	if r.err != nil {
		rtt = -1
	}
	switch {
	case s.braille && s.hasPending:
		s.blocks = append(s.blocks, getBrailleChar(s.pendingRTT, rtt))
		s.hasPending = false
	case s.braille:
		s.pendingRTT, s.hasPending = rtt, true
	case r.err != nil:
		s.blocks = append(s.blocks, red+bold+"!"+reset)
	default:
		s.blocks = append(s.blocks, getBlock(rtt))
	}
}

// flushPending draws a braille request still waiting for its pair (the
// last one of an odd run) as a half cell, so every request is on the bar.
func flushPending(s *stats) {
	if !s.braille || !s.hasPending {
		return
	}
	s.blocks = append(s.blocks, getBrailleHalf(s.pendingRTT))
	s.hasPending = false
}

func closePeriods(s *stats) {
	if s.currentPeriod != nil {
		s.periods = append(s.periods, *s.currentPeriod)
		s.currentPeriod = nil
	}
}
