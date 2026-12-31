package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
	flag "github.com/spf13/pflag"
)

// seen records what a test server was asked for.
type seen struct {
	conns    atomic.Int32
	mu       sync.Mutex
	requests []*http.Request
}

func (s *seen) add(r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests = append(s.requests, r)
}

// startHTTP3 starts an HTTP/3 server with a throwaway certificate.
func startHTTP3(t *testing.T) (addr string, got *seen) {
	t.Helper()
	return startHTTP3Handler(t, func(http.ResponseWriter, *http.Request) {})
}

func startHTTP3Handler(t *testing.T, handler http.HandlerFunc) (addr string, got *seen) {
	t.Helper()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return udp.LocalAddr().String(), serveHTTP3(t, udp, handler)
}

func serveHTTP3(t *testing.T, udp net.PacketConn, handler http.HandlerFunc) (got *seen) {
	t.Helper()
	cert := httptest.NewUnstartedServer(nil)
	cert.Config.ErrorLog = log.New(io.Discard, "", 0)
	cert.StartTLS()
	defer cert.Close()
	got = &seen{}
	s := &http3.Server{
		TLSConfig: http3.ConfigureTLSConfig(cert.TLS),
		Handler:   http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got.add(r); handler(w, r) }),
		ConnContext: func(ctx context.Context, _ *quic.Conn) context.Context {
			got.conns.Add(1)
			return ctx
		},
	}
	go func() { _ = s.Serve(udp) }()
	t.Cleanup(func() { _ = s.Close(); _ = udp.Close() })
	return got
}

// Each request is timed with its connection setup, as over TCP.
func TestHTTP3_OneConnectionPerRequest(t *testing.T) {
	t.Parallel()
	addr, got := startHTTP3(t)
	stdout, stderr, code := runHP(t, nil, "-3", "-k", "-i", "20ms", "-c", "20", addr)
	if code != 0 || !strings.Contains(stdout, "20 requests, 20 ok") {
		t.Fatalf("exit %d, stderr %q, output:\n%s\nwant 20 ok", code, stderr, stdout)
	}
	if n := got.conns.Load(); n != 20 {
		t.Errorf("%d connections for 20 requests; want 20", n)
	}
}

// openFiles counts the open files of this process, sockets included.
func openFiles(t *testing.T) int {
	t.Helper()
	d, err := os.Open("/dev/fd")
	if err != nil {
		t.Skip("no /dev/fd here")
	}
	defer func() { _ = d.Close() }()
	names, err := d.Readdirnames(-1)
	if err != nil {
		t.Fatal(err)
	}
	return len(names)
}

// A run may last for days, so each request must give its socket back. Not
// parallel: other tests open files as well.
func TestHTTP3_GivesSocketsBack(t *testing.T) {
	addr, _ := startHTTP3(t)
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	if err := flags.Parse([]string{"-3", "-k"}); err != nil {
		t.Fatal(err)
	}
	m := newMonitor(o, &plainView{o: o}, &target{host: addr, proto: protoHTTP3})

	const n = 30
	before := openFiles(t)
	for range n {
		if r := m.prepare(m.watches[0])(); r.err != nil {
			t.Fatal(r.err)
		}
	}
	// A socket is closed just after its connection.
	left := n
	for deadline := time.Now().Add(5 * time.Second); left > 2 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		left = openFiles(t) - before
	}
	if left > 2 {
		t.Errorf("%d files still open after %d requests", left, n)
	}
}

// Other programs hold UDP ports on this machine's addresses. hp must not send
// from one of them: the answer would go to the other program.
func TestHTTP3_KeepsOffPortsInUse(t *testing.T) {
	t.Parallel()
	for range 2000 {
		c, err := net.ListenPacket("udp", "127.0.0.1:0")
		if err != nil {
			break // the limit of open files: fewer will do
		}
		defer func() { _ = c.Close() }()
	}
	addr, _ := startHTTP3(t)
	stdout, stderr, code := runHP(t, nil, "-3", "-k", "-i", "10ms", "-c", "50", addr)
	wantSummary(t, stdout, stderr, code, "50 requests, 50 ok")
}
