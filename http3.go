package main

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"slices"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func newHTTP3Client(timeout time.Duration, insecure bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http3.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: insecure,
			},
			Dial:                   dialQUIC,
			MaxResponseHeaderBytes: maxHeaderBytes,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// fallbackDelay is how long the first address of a host has to answer before hp
// tries another one as well. Over TCP package net does the same.
const fallbackDelay = 300 * time.Millisecond

// dialQUIC connects to the first address of addr that answers.
func dialQUIC(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
	remotes, err := resolveUDP(ctx, addr)
	if err != nil {
		return nil, err
	}
	return firstToAnswer(ctx, len(remotes), dialer[*quic.Conn]{
		dial:     func(ctx context.Context, i int) (*quic.Conn, error) { return dialAddress(ctx, remotes[i], tlsCfg, cfg) },
		answered: hostAnswered,
		drop:     func(c *quic.Conn) { _ = c.CloseWithError(0, "") },
	})
}

type dialer[T any] struct {
	dial     func(ctx context.Context, i int) (T, error)
	answered func(error) bool // the host is there, and this is what it says
	drop     func(T)          // a connection that came too late
}

// firstToAnswer dials the first of n addresses, and the next one when that fails
// or takes longer than fallbackDelay. It returns the first connection or answer.
// When there is none, the error is that of the first address. The others end.
func firstToAnswer[T any](ctx context.Context, n int, d dialer[T]) (T, error) {
	type dialed struct {
		i    int
		conn T
		err  error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan dialed)
	over := make(chan struct{})
	defer close(over)
	started := 0
	start := func() {
		if started == n {
			return
		}
		i := started
		started++
		go func() {
			conn, err := d.dial(ctx, i)
			select {
			case results <- dialed{i, conn, err}:
			case <-over:
				if err == nil {
					d.drop(conn)
				}
			}
		}()
	}

	start()
	late := time.NewTicker(fallbackDelay)
	defer late.Stop()
	var first error
	for failed := 0; ; {
		select {
		case <-late.C:
			start()
		case r := <-results:
			if r.err == nil || d.answered(r.err) {
				return r.conn, r.err
			}
			if r.i == 0 {
				first = r.err
			}
			if failed++; failed == n {
				return r.conn, first
			}
			start()
		}
	}
}

// hostAnswered reports whether err came from the host, or from what it sent, as a
// certificate that is not trusted. Another address has nothing to add then. An
// internal error that is ours is a failed send, for example without a route.
func hostAnswered(err error) bool {
	if e, ok := errors.AsType[*quic.TransportError](err); ok {
		return e.Remote || e.ErrorCode != quic.InternalError
	}
	if _, ok := errors.AsType[*quic.ApplicationError](err); ok {
		return true
	}
	_, ok := errors.AsType[*quic.VersionNegotiationError](err)
	return ok
}

// dialAddress connects from a socket bound to this machine's address on the way to
// remote. The default is a socket on every address, and then macOS may pick a port
// that another program holds on one of them. The answers go to that program, and
// a host that is up looks lost.
func dialAddress(ctx context.Context, remote *net.UDPAddr, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
	// Connecting a UDP socket sends nothing. It asks for the route.
	route, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return nil, err
	}
	local := route.LocalAddr().(*net.UDPAddr)
	_ = route.Close()

	udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: local.IP, Zone: local.Zone})
	if err != nil {
		return nil, err
	}
	transport := &quic.Transport{Conn: udp}
	closeAll := func() {
		_ = transport.Close()
		_ = udp.Close()
	}
	conn, err := transport.DialEarly(ctx, remote, tlsCfg, cfg)
	if err != nil {
		closeAll()
		return nil, err
	}
	context.AfterFunc(conn.Context(), closeAll)
	return conn, nil
}

// resolveUDP returns the first IPv4 address, or else the first one, as
// net.ResolveUDPAddr does, which takes no context. When there is one of the other
// kind, it is the second.
func resolveUDP(ctx context.Context, addr string) ([]*net.UDPAddr, error) {
	host, service, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := net.DefaultResolver.LookupPort(ctx, "udp", service)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	var addrs []*net.UDPAddr
	for _, v4 := range []bool{true, false} {
		if i := slices.IndexFunc(ips, func(a net.IPAddr) bool { return (a.IP.To4() != nil) == v4 }); i >= 0 {
			addrs = append(addrs, &net.UDPAddr{IP: ips[i].IP, Port: port, Zone: ips[i].Zone})
		}
	}
	return addrs, nil
}
