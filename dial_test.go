package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/quic-go/quic-go"
)

// fakeDial is what happens at one address: after d a connection with this number,
// or err.
type fakeDial struct {
	after time.Duration
	err   error
}

// On a virtual clock, so the times are exact on any machine.
func TestFirstToAnswer(t *testing.T) {
	noRoute, noOther, says := errors.New("no route"), errors.New("no other route"), errors.New("the host says no")
	const never, late, timeout = time.Hour, fallbackDelay + 100*time.Millisecond, 3 * time.Second
	for _, tc := range []struct {
		name    string
		dials   []fakeDial
		conn    int // from 1; 0 for an error
		err     error
		took    time.Duration
		dialed  int // how many addresses were tried
		dropped int // how many connections came too late
	}{
		{"the first answers", []fakeDial{{0, nil}, {0, nil}}, 1, nil, 0, 1, 0},
		{"the first answers just in time", []fakeDial{{fallbackDelay - 1, nil}, {0, nil}}, 1, nil, fallbackDelay - 1, 1, 0},
		{"only one, slow", []fakeDial{{late, nil}}, 1, nil, late, 1, 0},
		{"the first is silent", []fakeDial{{never, nil}, {0, nil}}, 2, nil, fallbackDelay, 2, 0},
		{"the first fails at once", []fakeDial{{0, noRoute}, {1, nil}}, 2, nil, 1, 2, 0},
		{"the first is slow, the second silent", []fakeDial{{late, nil}, {never, nil}}, 1, nil, late, 2, 0},
		{"both answer, the second first", []fakeDial{{late, nil}, {1, nil}}, 2, nil, fallbackDelay + 1, 2, 1},
		{"the first says no", []fakeDial{{0, says}, {0, nil}}, 0, says, 0, 1, 0},
		{"both fail", []fakeDial{{0, noRoute}, {0, noOther}}, 0, noRoute, 0, 2, 0},
		{"both fail, the second first", []fakeDial{{late, noRoute}, {0, noOther}}, 0, noRoute, late, 2, 0},
		{"both silent", []fakeDial{{never, nil}, {never, nil}}, 0, context.DeadlineExceeded, timeout, 2, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				defer cancel()
				var dialed, ended, dropped atomic.Int32
				start := time.Now()
				conn, err := firstToAnswer(ctx, len(tc.dials), dialer[int]{
					dial: func(ctx context.Context, i int) (int, error) {
						dialed.Add(1)
						defer ended.Add(1)
						if tc.dropped > 0 { // an answer that is already on its way
							ctx = context.Background()
						}
						select {
						case <-time.After(tc.dials[i].after):
							return i + 1, tc.dials[i].err
						case <-ctx.Done():
							return 0, ctx.Err()
						}
					},
					answered: func(err error) bool { return err == says },
					drop:     func(int) { dropped.Add(1) },
				})
				if !errors.Is(err, tc.err) || err == nil && conn != tc.conn {
					t.Errorf("connection %d, error %v; want %d, %v", conn, err, tc.conn, tc.err)
				}
				if took := time.Since(start); took != tc.took {
					t.Errorf("took %v; want %v", took, tc.took)
				}
				// The other dial ends now, or with the answer that is on its way.
				if tc.dropped > 0 {
					time.Sleep(late)
				}
				synctest.Wait()
				if int(dialed.Load()) != tc.dialed || ended.Load() != dialed.Load() || int(dropped.Load()) != tc.dropped {
					t.Errorf("%d dialed, %d ended, %d connections closed; want %d, all, %d", dialed.Load(), ended.Load(), dropped.Load(), tc.dialed, tc.dropped)
				}
			})
		})
	}
}

// A name with two addresses, over real sockets: ::1 has a server, and 127.0.0.1 is
// silent, has a server too, or one whose certificate is not trusted (#37). Not
// parallel: it changes the resolver of the process and counts its files.
func TestHTTP3_SecondAddress(t *testing.T) {
	old := net.DefaultResolver
	net.DefaultResolver = fakeResolver(t, 0, true)
	defer func() { net.DefaultResolver = old }()
	ok := func(http.ResponseWriter, *http.Request) {}
	v6, v4 := samePort(t)
	got6 := serveHTTP3(t, v6, ok)
	name := "two.test." + portOf(v6.LocalAddr().String())
	ask := func(insecure bool) result {
		c := createClient(protoHTTP3, 10*time.Second, insecure)
		defer func() { _ = c.Transport.(io.Closer).Close() }()
		return measureRTT(c, getURLForProto(name, protoHTTP3), protoHTTP3)
	}

	before := openFiles(t)
	for range 3 {
		r := ask(true)
		if r.err != nil {
			t.Fatalf("127.0.0.1 is silent, and ::1 not: %v", r.err)
		}
		if r.rtt < fallbackDelay || r.timing.tls < fallbackDelay {
			t.Errorf("%v, of which %v handshake; want the wait of %v in both", r.rtt, r.timing.tls, fallbackDelay)
		}
		if sum := r.timing.dns + r.timing.connect + r.timing.tls + r.timing.firstByte; (sum - r.rtt).Abs() > time.Millisecond {
			t.Errorf("the parts add up to %v, the whole is %v", sum, r.rtt)
		}
	}
	left := 3
	for deadline := time.Now().Add(5 * time.Second); left > 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		left = openFiles(t) - before
	}
	if left > 0 {
		t.Errorf("%d files still open", left)
	}

	got4 := serveHTTP3(t, v4, ok)
	conns6 := got6.conns.Load()
	for range 3 {
		if r := ask(true); r.err != nil {
			t.Fatal(r.err)
		}
		wantFailure(t, ask(false).err, failTLS)
	}
	if n4, n6 := got4.conns.Load(), got6.conns.Load()-conns6; n4 < 3 || n6 != 0 {
		t.Errorf("%d connections to 127.0.0.1 and %d to ::1; want all to the first", n4, n6)
	}
}

// samePort opens one UDP port on ::1 and on 127.0.0.1.
func samePort(t *testing.T) (v6, v4 net.PacketConn) {
	t.Helper()
	for range 20 {
		var err error
		if v6, err = net.ListenPacket("udp6", "[::1]:0"); err != nil {
			t.Skip("no IPv6 here")
		}
		if v4, err = net.ListenPacket("udp4", "127.0.0.1"+portOf(v6.LocalAddr().String())); err == nil {
			t.Cleanup(func() { _ = v6.Close(); _ = v4.Close() })
			return v6, v4
		}
		_ = v6.Close()
	}
	t.Fatal("no port that is free on both addresses")
	return nil, nil
}

func TestHostAnswered(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want bool
	}{
		{&quic.TransportError{ErrorCode: quic.ConnectionRefused, Remote: true}, true},
		{&quic.TransportError{ErrorCode: quic.InternalError, Remote: true}, true},
		{&quic.TransportError{ErrorCode: 0x100 + 42}, true}, // a bad certificate, found here
		{&quic.TransportError{ErrorCode: quic.InternalError}, false},
		{&quic.ApplicationError{ErrorCode: 0x100, Remote: true}, true},
		{&quic.VersionNegotiationError{}, true},
		{&quic.HandshakeTimeoutError{}, false},
		{&net.OpError{Op: "dial", Err: errors.New("no route to host")}, false},
		{context.DeadlineExceeded, false},
	} {
		if got := hostAnswered(tc.err); got != tc.want {
			t.Errorf("%T %v: %v; want %v", tc.err, tc.err, got, tc.want)
		}
	}
}
