package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// startTCP starts a server on a local port: plain HTTP, or TLS with or without HTTP/2.
func startTCP(t *testing.T, kind string, handler http.HandlerFunc) (addr string, got *seen) {
	t.Helper()
	got = &seen{}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.add(r)
		if handler != nil {
			handler(w, r)
		}
	}))
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.Config.ConnContext = func(ctx context.Context, _ net.Conn) context.Context {
		got.conns.Add(1)
		return ctx
	}
	switch kind {
	case "plain":
		s.Start()
	case "tls":
		s.StartTLS()
	case "tls+h2":
		s.EnableHTTP2 = true
		s.StartTLS()
	default:
		t.Fatalf("no server of kind %q", kind)
	}
	t.Cleanup(s.Close)
	return s.Listener.Addr().String(), got
}

// startSilent accepts connections and never answers.
func startSilent(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() { close(done); _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() { <-done; _ = c.Close() }()
		}
	}()
	return l.Addr().String()
}

// protocols are the protocols the server was asked in, in order, without repeats.
func (s *seen) protocols() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, r := range s.requests {
		if len(out) == 0 || out[len(out)-1] != r.Proto {
			out = append(out, r.Proto)
		}
	}
	return strings.Join(out, " ")
}

func wantSummary(t *testing.T, stdout, stderr string, code int, want string) {
	t.Helper()
	if code != 0 || !strings.Contains(stdout, want) {
		t.Errorf("exit %d, stderr %q, output:\n%s\nwant %q", code, stderr, stdout, want)
	}
}

func TestProtocols(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ flag, server, proto, header string }{
		{"-1", "plain", "HTTP/1.1", "(HTTP/1.1)"},
		{"", "tls+h2", "HTTP/1.1", "(HTTPS)"},
		{"-2", "tls+h2", "HTTP/2.0", "(HTTP/2)"},
		{"-3", "h3", "HTTP/3.0", "(HTTP/3)"},
	} {
		t.Run(tc.header, func(t *testing.T) {
			start := func() (string, *seen) {
				if tc.server == "h3" {
					return startHTTP3(t)
				}
				return startTCP(t, tc.server, nil)
			}
			args := append(strings.Fields(tc.flag), "-i", "10ms", "-c", "3")

			// The certificate of the server is not trusted, so -k decides. A
			// server of its own: it may count a connection after hp has ended.
			if tc.flag != "-1" {
				addr, _ := start()
				stdout, stderr, code := runHP(t, nil, append(args, addr)...)
				wantSummary(t, stdout, stderr, code, "3 requests, 0 ok, 3 failed, 100% loss")
			}
			addr, got := start()
			stdout, stderr, code := runHP(t, nil, append(args, "-k", addr)...)
			wantSummary(t, stdout, stderr, code, "3 requests, 3 ok, 0 failed, 0% loss")

			if header := ansiEscape.ReplaceAllString(strings.SplitN(stdout, "\n", 2)[0], ""); !strings.Contains(header, addr) || !strings.HasSuffix(header, tc.header) {
				t.Errorf("header %q; want %s and %s", header, addr, tc.header)
			}
			if p := got.protocols(); p != tc.proto {
				t.Errorf("the server was asked in %q; want %q", p, tc.proto)
			}
			if n := got.conns.Load(); n != 3 {
				t.Errorf("%d connections for 3 requests; want 3", n)
			}
			if m := got.requests[0].Method; m != http.MethodHead {
				t.Errorf("method %s; want HEAD", m)
			}
		})
	}
}

// Any answer counts, and a redirect is not followed.
func TestAnyAnswerIsUp(t *testing.T) {
	t.Parallel()
	for _, status := range []int{http.StatusMovedPermanently, http.StatusNotFound, http.StatusServiceUnavailable} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			addr, got := startTCP(t, "plain", func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(status)
			})
			stdout, stderr, code := runHP(t, nil, "-1", "-c", "1", addr)
			wantSummary(t, stdout, stderr, code, "1 requests, 1 ok")
			if len(got.requests) != 1 {
				t.Errorf("the server saw %d requests; want 1", len(got.requests))
			}
		})
	}
}

func TestLostRequests(t *testing.T) {
	t.Parallel()
	noHTTP2, _ := startTCP(t, "tls", nil)
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"refused", []string{"-1", "127.0.0.1:1"}},
		{"no answer", []string{"-1", "-t", "100ms", startSilent(t)}},
		{"no answer to the TLS handshake", []string{"-t", "100ms", startSilent(t)}},
		{"no HTTP/3 there", []string{"-3", "-t", "100ms", "127.0.0.1:1"}},
		{"-2 without HTTP/2", []string{"-2", "-k", noHTTP2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			start := time.Now()
			stdout, stderr, code := runHP(t, nil, append([]string{"-i", "10ms", "-c", "2"}, tc.args...)...)
			// Well under the default timeout of 5 s, so -t counts.
			if d := time.Since(start); d > 4*time.Second {
				t.Errorf("took %v", d)
			}
			wantSummary(t, stdout, stderr, code, "2 requests, 0 ok, 2 failed, 100% loss")
			if strings.Contains(stdout, "round-trip") || !strings.Contains(stdout, "timeline:") {
				t.Errorf("want a timeline and no round-trip line:\n%s", stdout)
			}
		})
	}
}

// After 3 failures and before the first success hp steps down to the first
// protocol that answers. Only -D reaches plain HTTP.
func TestDowngrade(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		flags, server string
		to            string // "" for no downgrade
		asked         string // what the server saw
	}{
		{"-3 -d", "tls+h2", "HTTP/2", "HTTP/2.0"},
		{"-2 -d", "tls", "HTTPS", "HTTP/1.1"},
		{"-d", "plain", "", ""},
		{"-D", "plain", "HTTP/1.1", "HTTP/1.1"},
		{"-3 -D", "plain", "HTTP/1.1", "HTTP/1.1"},
		{"-3", "tls+h2", "", ""},
	} {
		t.Run(tc.flags+" "+tc.server, func(t *testing.T) {
			t.Parallel()
			addr, got := startTCP(t, tc.server, nil)
			// -t is far above what a busy machine needs for a handshake: a
			// probe that times out there would change the outcome. Without an
			// answer the third request is lost after 2.1 s, when 8 are sent, so
			// the last ones go out after the downgrade.
			args := append(strings.Fields(tc.flags), "-k", "-i", "300ms", "-t", "1500ms", "-c", "10", addr)
			stdout, stderr, code := runHPInTerminal(t, nil, args...)
			if tc.to == "" {
				wantSummary(t, stdout, stderr, code, "10 requests, 0 ok, 10 failed")
				if strings.Contains(stdout, "Downgrading") {
					t.Errorf("unexpected downgrade:\n%s", stdout)
				}
			} else {
				if code != 0 || !strings.Contains(stdout, "↓ Downgrading to "+tc.to+" (3 initial failures)") {
					t.Errorf("exit %d, stderr %q; want a downgrade to %s:\n%s", code, stderr, tc.to, stdout)
				}
				before, _, _ := strings.Cut(ansiEscape.ReplaceAllString(stdout, ""), "↓ Downgrading")
				if !strings.Contains(before, "3/3 (100%) lost") || strings.Contains(before, "4/4") {
					t.Errorf("want the downgrade right after the third failure:\n%s", before)
				}
				if strings.Contains(stdout, " 0 ok") || !strings.Contains(stdout, "UP  ") {
					t.Errorf("no answer after the downgrade:\n%s", stdout)
				}
			}
			if p := got.protocols(); !strings.HasSuffix(p, tc.asked) || (tc.asked == "") != (p == "") {
				t.Errorf("the server was asked in %q; want %q at the end", p, tc.asked)
			}
		})
	}
}

// A host that answered once is never downgraded: a later loss is an outage. A
// probe would find an answer here: a TLS server answers plain HTTP with a 400.
func TestDowngrade_NotAfterASuccess(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	addr, _ := startTCP(t, "tls", func(http.ResponseWriter, *http.Request) {
		if n.Add(1) > 1 {
			panic(http.ErrAbortHandler) // closes the connection
		}
	})
	// The interval is long enough for the first request to arrive first, also on
	// a busy machine.
	stdout, stderr, code := runHP(t, nil, "-D", "-k", "-i", "400ms", "-c", "5", addr)
	wantSummary(t, stdout, stderr, code, "5 requests, 1 ok, 4 failed, 80% loss")
	if strings.Contains(stdout, "Downgrading") {
		t.Errorf("unexpected downgrade:\n%s", stdout)
	}
}

// The probe is for the protocols below the one that failed, not for that one: here
// it would answer now, and hp would stay with it.
func TestDowngrade_NotToTheSameProtocol(t *testing.T) {
	t.Parallel()
	addr, got := startTCP(t, "tls+h2", nil)
	if p := lowerWorkingProto(addr, protoHTTP2, protoHTTPS, 20*time.Second, true); p != protoHTTPS {
		t.Errorf("from HTTP/2 to %s; want HTTPS", protoNames[p])
	}
	if p := got.protocols(); p != "HTTP/1.1" {
		t.Errorf("the server was asked in %q; want HTTP/1.1 alone", p)
	}
}

func TestTargetForms(t *testing.T) {
	t.Parallel()
	plain, _ := startTCP(t, "plain", nil)
	tls, got := startTCP(t, "tls", nil)
	for _, args := range [][]string{{"-1", "http://" + plain}, {"-1", "https://" + plain}, {"https://" + tls}} {
		stdout, stderr, code := runHP(t, nil, append(args, "-k", "-c", "1")...)
		wantSummary(t, stdout, stderr, code, "1 requests, 1 ok")
	}

	// http:// without -1 is not turned into HTTPS without a word.
	before := got.conns.Load()
	stdout, stderr, code := runHP(t, nil, "-k", "-c", "1", "http://"+tls)
	if code != 1 || stdout != "" || stderr != "Error: for http:// use -1: hp -1 "+tls+"\n" || got.conns.Load() != before {
		t.Errorf("http:// without -1: exit %d, stdout %q, stderr %q, %d connections", code, stdout, stderr, got.conns.Load()-before)
	}

	l, err := net.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	go func() { _ = http.Serve(l, nil) }()
	t.Cleanup(func() { _ = l.Close() })
	stdout, stderr, code = runHP(t, nil, "-1", "-c", "1", l.Addr().String())
	wantSummary(t, stdout, stderr, code, "1 requests, 1 ok")
	// Without a port hp adds the brackets.
	stdout, _, code = runHP(t, nil, "-1", "-c", "1", "-t", "1s", "::1")
	if code != 0 || !strings.Contains(stdout, "--- [::1] hp statistics") {
		t.Errorf("exit %d, want a run against [::1]:\n%s", code, stdout)
	}
}
