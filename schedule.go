package main

import (
	"os"
	"time"
)

// result is one finished request.
type result struct {
	sentAt time.Time
	proto  int
	rtt    time.Duration
	status int    // the HTTP status of an answer
	timing timing // the parts of rtt
	err    error
}

// height is what braille shows: the latency, or -1 for a lost request.
func (r result) height() time.Duration {
	if r.err != nil {
		return -1
	}
	return r.rtt
}

// inOrder releases results in send order: a result waits until every
// earlier request has finished.
type inOrder struct {
	next int
	held map[int]result
}

func (q *inOrder) add(seq int, r result) []result {
	if q.held == nil {
		q.held = map[int]result{}
	}
	q.held[seq] = r
	var out []result
	for {
		r, ok := q.held[q.next]
		if !ok {
			return out
		}
		delete(q.held, q.next)
		out = append(out, r)
		q.next++
	}
}

// nextSend returns the start time of the request after the one scheduled
// at prev. After a stall (a downgrade probe, Ctrl-Z) it returns now, so
// sending resumes with one request instead of a burst of missed ones.
func nextSend(prev, now time.Time, gap time.Duration) time.Time {
	next := prev.Add(gap)
	if next.Before(now) {
		return now
	}
	return next
}

// signals are the signals hp handles itself. They are served by the goroutine
// that owns the stats, between two results, so nothing reads or draws the stats
// while a result is being added.
type signals struct {
	ch <-chan os.Signal
	on func(os.Signal) (stop bool)
}

// await runs f on its own goroutine and serves signals until f returns, so a
// slow f (a downgrade probe) does not hold up Ctrl+C. stop means that a signal
// ended the run first.
func await[T any](sig signals, f func() T) (v T, stop bool) {
	done := make(chan T, 1)
	go func() { done <- f() }()
	for {
		select {
		case v = <-done:
			return v, false
		case s := <-sig.ch:
			if sig.on(s) {
				return v, true
			}
		}
	}
}

// loop starts a request to every target each gap(), whatever earlier requests
// are doing, so a slow or timed-out request never stretches the time scale of a
// bar. It is the one goroutine that owns the stats and the output.
type loop struct {
	count   int // requests to each target; 0 has no limit
	targets int
	gap     func() time.Duration
	prepare func(target int) func() result // runs on the loop when a request starts; returns the blocking measurement
	handle  func(target int, r result) (stop bool)
	signals signals

	done chan func() (stop bool)
	quit chan struct{}
}

// background runs work on a goroutine of its own, and what work returns on the
// loop. After the end of the loop that is dropped.
func (l *loop) background(work func() (done func() (stop bool))) {
	go func() {
		select {
		case l.done <- work():
		case <-l.quit:
		}
	}()
}

// run returns once count results of every target are handled, or when handle or
// a signal says stop. Results are handled in the send order of their target;
// requests still in flight at the end are dropped. stopped is false after the last
// result.
func (l *loop) run() (stopped bool) {
	l.done, l.quit = make(chan func() bool), make(chan struct{})
	defer close(l.quit)
	order := make([]inOrder, l.targets)
	timer := time.NewTimer(0)
	next := time.Now()
	sent, handled := 0, 0
	for l.count == 0 || handled < l.count*l.targets {
		select {
		case <-timer.C:
			for target := range l.targets {
				run, seq := l.prepare(target), sent
				l.background(func() func() bool {
					r := run()
					return func() (stop bool) {
						for _, r := range order[target].add(seq, r) {
							if l.handle(target, r) {
								return true
							}
							handled++
						}
						return false
					}
				})
			}
			sent++
			if l.count == 0 || sent < l.count {
				next = nextSend(next, time.Now(), l.gap())
				timer.Reset(time.Until(next))
			}
		case done := <-l.done:
			if done() {
				return true
			}
		case s := <-l.signals.ch:
			if l.signals.on(s) {
				return true
			}
		}
	}
	return false
}
