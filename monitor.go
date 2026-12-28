package main

import (
	"io"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"time"
)

// monitor watches one target: it sends the requests, and it adds the results to
// the stats and shows them. Everything but the requests themselves runs on one
// goroutine.
type monitor struct {
	o       *options
	target  *target
	client  *http.Client
	stats   *stats
	view    view
	signals signals
	sigCh   chan os.Signal

	consecutiveFailures int // with the current protocol
}

func newMonitor(o *options, t *target, v view) *monitor {
	m := &monitor{
		o:      o,
		target: t,
		client: createClient(t.proto, *o.timeout, *o.insecure),
		stats:  &stats{min: time.Hour, braille: *o.useBraille},
		view:   v,
		sigCh:  make(chan os.Signal, 8),
	}
	m.signals = signals{ch: m.sigCh, on: m.onSignal}
	return m
}

// run watches the target until the last request, or Ctrl+C, and prints the summary.
func (m *monitor) run() {
	signal.Notify(m.sigCh, append(jobControlSignals, os.Interrupt)...)
	m.view.start(m.target)
	runFixedRate(*m.o.count, m.gap, m.prepare, m.handle, m.signals)
	closePeriods(m.stats)
	m.view.finish(m.target, m.stats)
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
	m.view.redraw(m.stats)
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
func (m *monitor) prepare() func() result {
	c, u, p, sentAt := m.client, m.target.url(), m.target.proto, time.Now()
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
		rtt, status, err := measureRTT(c, u, p)
		return result{sentAt: sentAt, proto: p, rtt: rtt, status: status, err: err}
	}
}

// handle takes the results in send order.
func (m *monitor) handle(r result) (stop bool) {
	recordResult(m.stats, r)
	m.view.result(m.stats, r)
	switch {
	case r.err == nil:
		m.consecutiveFailures = 0
	case r.proto == m.target.proto:
		m.consecutiveFailures++
	}

	// Downgrade only at startup, before the first success
	if m.consecutiveFailures < 3 || m.target.proto <= m.o.minProto() || m.stats.count > 0 {
		return false
	}
	return m.downgrade()
}

// downgrade steps down to the first lower protocol that answers, if one does.
func (m *monitor) downgrade() (stop bool) {
	from := m.target.proto
	p, stop := await(m.signals, func() int {
		return lowerWorkingProto(m.target.name(), from, m.o.minProto(), *m.o.timeout, *m.o.insecure)
	})
	if stop || p == from {
		return stop
	}
	m.target.proto = p
	m.client = createClient(p, *m.o.timeout, *m.o.insecure)
	m.consecutiveFailures = 0
	m.view.downgraded(m.target)
	return false
}
