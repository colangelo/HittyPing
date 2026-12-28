package main

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/http/httptrace"
	"strings"
	"sync/atomic"
	"time"
)

// steps notes when a request reached each step, as the time since its start; 0
// is never. A dial may go on after its request has ended, hence the atomics.
type steps struct {
	start     time.Duration // on clock
	resolved  atomic.Int64
	secure    atomic.Int64 // when TLS started
	connected atomic.Int64 // ready to send
	tlsFailed atomic.Bool
}

func startSteps() *steps { return &steps{start: clock()} }

func (s *steps) elapsed() time.Duration { return clock() - s.start }

func (s *steps) trace() context.Context {
	mark := func(step *atomic.Int64) { step.Store(int64(max(s.elapsed(), 1))) }
	return httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		DNSDone: func(httptrace.DNSDoneInfo) { mark(&s.resolved) },
		// With a proxy that speaks TLS there are two handshakes. The last one,
		// with the host, counts: before it there is no way to the host.
		TLSHandshakeStart: func() { mark(&s.secure) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err != nil {
				s.tlsFailed.Store(true)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { mark(&s.connected) },
	})
}

// timing is where the time of a request went. The parts add up to the whole. 0
// is a step that did not happen.
type timing struct {
	dns, connect, tls, firstByte time.Duration
}

// timing splits the time of an answered request at its steps.
func (s *steps) timing(rtt time.Duration, proto int) timing {
	at := func(step *atomic.Int64) time.Duration { return time.Duration(step.Load()) }
	part := func(from, to time.Duration) time.Duration { return max(to-from, 1) }
	resolved, secure, connected := at(&s.resolved), at(&s.secure), at(&s.connected)

	t := timing{dns: resolved, firstByte: part(connected, rtt)}
	switch {
	case proto == protoHTTP3: // one handshake connects and does TLS
		t.tls = part(resolved, connected)
	case secure > 0:
		t.connect, t.tls = part(resolved, secure), part(secure, connected)
	default:
		t.connect = part(resolved, connected)
	}
	return t
}

func (t *timing) add(more timing) {
	t.dns += more.dns
	t.connect += more.connect
	t.tls += more.tls
	t.firstByte += more.firstByte
}

// average describes the sum of n timings for the summary. It leaves out what
// did not happen.
func (t timing) average(n int) string {
	tls := "tls"
	if t.connect == 0 {
		tls = "quic handshake"
	}
	var names, values []string
	for _, step := range []struct {
		name string
		sum  time.Duration
	}{{"dns", t.dns}, {"connect", t.connect}, {tls, t.tls}, {"first byte", t.firstByte}} {
		if step.sum > 0 {
			names = append(names, step.name)
			values = append(values, fmt.Sprintf("%.1f", float64(step.sum)/float64(n)/float64(time.Millisecond)))
		}
	}
	return "average " + strings.Join(names, "/") + " = " + strings.Join(values, "/") + " ms"
}
