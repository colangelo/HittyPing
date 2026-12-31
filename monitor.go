package main

import (
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"time"
)

// watch is one target during a run: how it is asked, and what came back.
type watch struct {
	target *target
	client *http.Client
	stats  *stats

	consecutiveFailures int  // with the current protocol
	probing             bool // looking for a lower protocol
}

// monitor sends the requests to all targets, and it adds the results to the
// stats and shows them. Everything but the requests themselves runs on one
// goroutine.
type monitor struct {
	o       *options
	watches []*watch
	view    view
	loop    *loop
	sigCh   chan os.Signal
}

func newMonitor(o *options, v view, targets ...*target) *monitor {
	m := &monitor{o: o, view: v, sigCh: make(chan os.Signal, 8)}
	for _, t := range targets {
		m.watches = append(m.watches, &watch{
			target: t,
			client: createClient(t.proto, *o.timeout, *o.insecure),
			stats:  &stats{min: time.Hour, braille: *o.useBraille, showTiming: *o.timing},
		})
	}
	m.loop = &loop{
		count:   *o.count,
		targets: len(targets),
		gap:     m.gap,
		prepare: func(i int) func() result { return m.prepare(m.watches[i]) },
		handle:  func(i int, r result) bool { return m.handle(m.watches[i], r) },
		signals: signals{ch: m.sigCh, on: m.onSignal},
	}
	return m
}

// run watches the targets until the last request, or Ctrl+C, and prints the summary.
func (m *monitor) run() {
	signal.Notify(m.sigCh, append(jobControlSignals, os.Interrupt)...)
	m.view.start(m.watches)
	interrupted := m.loop.run()
	for _, w := range m.watches {
		closePeriods(w.stats)
	}
	m.view.finish(interrupted)
}

// onSignal serves a signal as an event of the request loop. Ctrl+C ends the
// run, and the summary follows as after the last request.
func (m *monitor) onSignal(sig os.Signal) (stop bool) {
	if sig == os.Interrupt {
		return true
	}
	if isSuspend(sig) {
		if !canSuspend() {
			return false
		}
		m.view.pause()
		stop = suspend(m.sigCh)
		m.view.unpause()
	}
	// Resumed, also after a SIGSTOP from outside.
	m.view.redraw()
	return stop
}

// gap is the time from one request to the next.
func (m *monitor) gap() time.Duration {
	d := *m.o.interval
	if *m.o.jitter > 0 {
		d += time.Duration(rand.Int63n(int64(*m.o.jitter)))
	}
	return d
}

// prepare captures client, URL and protocol when the request starts: a
// downgrade must not switch the protocol under requests already in flight.
func (m *monitor) prepare(w *watch) func() result {
	c, u, p, sentAt := w.client, w.target.url(), w.target.proto, time.Now()
	if p == protoHTTP2 || p == protoHTTP3 {
		// A shared transport of these gives a request the connection that an
		// earlier one set up, so its time would lack the setup.
		c = createClient(p, *m.o.timeout, *m.o.insecure)
	}
	return func() result {
		// An HTTP/3 transport holds a UDP socket until it is closed.
		if t, ok := c.Transport.(io.Closer); ok {
			defer func() { _ = t.Close() }()
		}
		r := measureRTT(c, u, p)
		r.sentAt, r.proto = sentAt, p
		return r
	}
}

// handle takes the results of a target in send order.
func (m *monitor) handle(w *watch, r result) (stop bool) {
	recordResult(w.stats, r)
	m.view.result(w, r)
	switch {
	case r.err == nil:
		w.consecutiveFailures = 0
	case r.proto == w.target.proto:
		w.consecutiveFailures++
	}

	// Downgrade only at startup, before the first success
	if w.consecutiveFailures < 3 || w.target.proto <= m.o.minProto() || w.stats.count > 0 {
		return false
	}
	return m.downgrade(w)
}

// downgrade steps down to the first lower protocol that answers, if one does.
func (m *monitor) downgrade(w *watch) (stop bool) {
	name, from := w.target.name(), w.target.proto
	probe := func() int {
		return lowerWorkingProto(name, from, m.o.minProto(), *m.o.timeout, *m.o.insecure)
	}
	if !m.o.several {
		p, stop := await(m.loop.signals, probe)
		if !stop {
			m.stepDown(w, p)
		}
		return stop
	}
	// The other targets go on meanwhile, and so does this one: its bar has the
	// same time axis.
	if !w.probing {
		w.probing = true
		m.loop.background(func() func() bool {
			p := probe()
			return func() bool {
				w.probing = false
				if w.stats.count == 0 {
					m.stepDown(w, p)
				}
				return false
			}
		})
	}
	return false
}

func (m *monitor) stepDown(w *watch, p int) {
	if p == w.target.proto {
		return
	}
	w.target.proto = p
	w.client = createClient(p, *m.o.timeout, *m.o.insecure)
	w.consecutiveFailures = 0
	m.view.downgraded(w)
}
