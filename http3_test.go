package main

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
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
	cert := httptest.NewUnstartedServer(nil)
	cert.Config.ErrorLog = log.New(io.Discard, "", 0)
	cert.StartTLS()
	defer cert.Close()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	got = &seen{}
	s := &http3.Server{
		TLSConfig: http3.ConfigureTLSConfig(cert.TLS),
		Handler:   http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got.add(r) }),
		ConnContext: func(ctx context.Context, _ *quic.Conn) context.Context {
			got.conns.Add(1)
			return ctx
		},
	}
	go func() { _ = s.Serve(udp) }()
	t.Cleanup(func() { _ = s.Close(); _ = udp.Close() })
	return udp.LocalAddr().String(), got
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

// A run may last for days: with 100 open files allowed, 160 requests pass only
// when each one gives its socket back. An answer may take over 1 s before
// requests in flight alone reach the limit.
func TestHTTP3_GivesSocketsBack(t *testing.T) {
	t.Parallel()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("needs sh for ulimit")
	}
	addr, _ := startHTTP3(t)
	hp := hpCommand(nil, "-3", "-k", "-i", "15ms", "-c", "160", addr)
	cmd := exec.Command(sh, append([]string{"-c", `ulimit -n 100 && exec "$0" "$@"`, hp.Path}, hp.Args[1:]...)...)
	cmd.Env = hp.Env
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "160 requests, 160 ok") {
		_, summary, _ := strings.Cut(string(out), "hp statistics")
		t.Errorf("%v, want 160 ok; summary:%s", err, summary)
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
