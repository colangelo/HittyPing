package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http/httptrace"
	"net/url"
	"runtime"
	"sync/atomic"
	"syscall"

	"github.com/quic-go/quic-go"
)

// The kinds of failure. --json shows them, so scripts depend on the words.
const (
	failDNS      = "dns"
	failRefused  = "refused"
	failTimeout  = "timeout"
	failTLS      = "tls"
	failProtocol = "protocol" // connected, but no valid answer
	failOther    = "other"
)

// failure is why a request was lost.
type failure struct {
	kind string
	err  error
}

func (f *failure) Error() string { return f.err.Error() }
func (f *failure) Unwrap() error { return f.err }

// steps notes how far a request got. Many errors of net/http and
// crypto/tls are plain text, so where it failed says more than the error does.
// A dial may go on after its request has ended, hence the atomics.
type steps struct {
	tlsFailed, connected atomic.Bool
}

func (s *steps) trace() context.Context {
	return httptrace.WithClientTrace(context.Background(), &httptrace.ClientTrace{
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err != nil {
				s.tlsFailed.Store(true)
			}
		},
		GotConn: func(httptrace.GotConnInfo) { s.connected.Store(true) },
	})
}

// failure tells the kind of an error of http.Client.Do.
func (s *steps) failure(err error) *failure {
	// The text is about the cause: the method and the URL are known.
	if u, ok := errors.AsType[*url.Error](err); ok {
		err = u.Err
	}
	return &failure{s.kind(err), err}
}

func (s *steps) kind(err error) string {
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return failDNS
	}
	if e, ok := errors.AsType[net.Error](err); ok && e.Timeout() {
		return failTimeout
	}
	if isRefused(err) {
		return failRefused
	}
	if s.tlsFailed.Load() || isTLSAlert(err) {
		return failTLS
	}
	if s.connected.Load() {
		return failProtocol
	}
	return failOther
}

func isRefused(err error) bool {
	if e, ok := errors.AsType[*quic.TransportError](err); ok {
		return e.ErrorCode == quic.ConnectionRefused
	}
	const wsaeConnRefused = syscall.Errno(10061) // Windows does not use ECONNREFUSED
	return errors.Is(err, syscall.ECONNREFUSED) || runtime.GOOS == "windows" && errors.Is(err, wsaeConnRefused)
}

// isTLSAlert finds the failures of a handshake that no trace shows: over QUIC,
// and with TLS 1.3 a server that refuses once the client is done.
func isTLSAlert(err error) bool {
	if e, ok := errors.AsType[*quic.TransportError](err); ok {
		return e.ErrorCode.IsCryptoError()
	}
	e, ok := errors.AsType[*net.OpError](err)
	return ok && e.Op == "remote error" // how crypto/tls reports an alert
}
