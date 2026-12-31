package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	flag "github.com/spf13/pflag"
)

const setupTime = 35 * time.Millisecond

// slowSetup is a listener whose connections answer the first bytes late, as a
// distant host does. It counts the connections.
type slowSetup struct {
	net.Listener
	conns atomic.Int32
}

type slowConn struct {
	net.Conn
	once sync.Once
}

func (l *slowSetup) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.conns.Add(1)
	return &slowConn{Conn: c}, nil
}

func (c *slowConn) Read(p []byte) (int, error) {
	c.once.Do(func() { wait(setupTime) })
	return c.Conn.Read(p)
}

// With -2 and a connection setup longer than the interval, setups overlap. Each
// request must still open one connection of its own and be timed on that one.
func TestHTTP2_OneConnectionPerRequest(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	l := &slowSetup{Listener: s.Listener}
	s.Listener = l
	s.EnableHTTP2 = true
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.StartTLS()
	defer s.Close()

	stdout, stderr, code := runHP(t, nil, "-2", "-k", "-i", "10ms", "-c", "50", s.Listener.Addr().String())
	if code != 0 || !strings.Contains(stdout, "50 requests, 50 ok") {
		t.Fatalf("exit %d, stderr %q, output:\n%s\nwant 50 ok", code, stderr, stdout)
	}
	if n := l.conns.Load(); n != 50 {
		t.Errorf("%d connections for 50 requests; want 50", n)
	}
	_, times, _ := strings.Cut(stdout, "round-trip min/avg/max = ")
	var fastest int64
	if _, err := fmt.Sscanf(times, "%d/", &fastest); err != nil || fastest < setupTime.Milliseconds() {
		t.Errorf("fastest answer %d ms (%v); want at least the %v of a connection setup", fastest, err, setupTime)
	}
}

// A request that starts just when the connection of another one gets ready must not
// take it: it would be timed without a TLS handshake. That is a short moment, hence
// many requests without a pause.
func TestHTTP2_NoRequestTakesAnothersConnection(t *testing.T) {
	t.Parallel()
	const workers, each = 16, 100
	addr, _ := startTCP(t, "tls+h2", nil)
	flags := flag.NewFlagSet("hp", flag.ContinueOnError)
	o := defineFlags(flags)
	if err := flags.Parse([]string{"-2", "-k", "-t", "30s"}); err != nil {
		t.Fatal(err)
	}
	m := newMonitor(o, &plainView{o: o}, &target{host: addr, proto: protoHTTP2})
	var taken atomic.Int32
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for range each {
				r := m.prepare(m.watches[0])()
				if r.err != nil {
					t.Error(r.err)
					return
				}
				if r.timing.tls == 0 {
					taken.Add(1)
				}
			}
		})
	}
	wg.Wait()
	if n := taken.Load(); n > 0 {
		t.Errorf("%d of %d requests had no handshake of their own", n, workers*each)
	}
}
