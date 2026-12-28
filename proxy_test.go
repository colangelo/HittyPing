package main

import (
	"bufio"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The hosts of these tests, so that no query leaves the machine:
// onlyViaProxy resolves nowhere, and only a proxy can answer for it.
// directHost is found on the machine itself, where case does not matter, and is not
// "localhost" for the proxy rules, which never use a proxy for that one.
const (
	onlyViaProxy = "hp.test:443"
	directHost   = "LOCALHOST"
)

// localProxy is an HTTP and SOCKS5 proxy on one port. It leads every connection
// to backend, whatever host is asked for, and counts them.
type localProxy struct {
	addr string
	used atomic.Int32
}

func startProxy(t *testing.T, backend string) *localProxy {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	p := &localProxy{addr: l.Addr().String()}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go p.serve(c, backend)
		}
	}()
	return p
}

func (p *localProxy) serve(c net.Conn, backend string) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	first, err := r.Peek(1)
	if err != nil {
		return
	}
	up, err := net.Dial("tcp", backend)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()

	if first[0] == 5 {
		// Greeting: version, number of methods, methods. Then the request:
		// version, connect, 0, type 3 (name), length, name, port.
		head := make([]byte, 2)
		if _, err := io.ReadFull(r, head); err != nil {
			return
		}
		_, _ = io.CopyN(io.Discard, r, int64(head[1]))
		_, _ = c.Write([]byte{5, 0})
		req := make([]byte, 5)
		if _, err := io.ReadFull(r, req); err != nil || req[3] != 3 {
			return
		}
		_, _ = io.CopyN(io.Discard, r, int64(req[4])+2)
		_, _ = c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	} else {
		req, err := http.ReadRequest(r)
		if err != nil {
			return
		}
		if req.Method == http.MethodConnect {
			_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
		} else if err := req.Write(up); err != nil {
			return
		}
	}
	p.used.Add(1)
	go func() { _, _ = io.Copy(up, r) }()
	_, _ = io.Copy(c, up)
}

// backends starts a plain and a TLS server on local ports and returns their addresses.
func backends(t *testing.T) (plain, tls string) {
	t.Helper()
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	quiet := log.New(io.Discard, "", 0)
	h := httptest.NewUnstartedServer(ok)
	h.Config.ErrorLog = quiet
	h.Start()
	t.Cleanup(h.Close)
	s := httptest.NewUnstartedServer(ok)
	s.Config.ErrorLog = quiet
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return h.Listener.Addr().String(), s.Listener.Addr().String()
}

// hpViaEnv runs hp with env, with a resolver that reads /etc/hosts itself. On
// Windows that file has no localhost: there the system knows the name.
func hpViaEnv(t *testing.T, env string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	vars := strings.Fields(env)
	if runtime.GOOS != "windows" {
		vars = append(vars, "GODEBUG=netdns=go")
	}
	return runHP(t, vars, append([]string{"-k", "-i", "10ms"}, args...)...)
}

func portOf(addr string) string { return addr[strings.LastIndex(addr, ":"):] }

func TestProxy_EveryVariable(t *testing.T) {
	t.Parallel()
	plain, tls := backends(t)
	for _, tc := range []struct {
		flag, env     string
		bothSpellings bool
	}{
		{"", "HTTPS_PROXY=P", false},
		{"", "https_proxy=P", false},
		{"", "ALL_PROXY=P", false},
		{"", "all_proxy=P", false},
		{"-2", "ALL_PROXY=P", false},
		{"-1", "HTTP_PROXY=P", false},
		{"-1", "http_proxy=P", false},
		{"-1", "ALL_PROXY=P", false},
		{"-1", "all_proxy=P", false},
		// The variable of the scheme wins over ALL_PROXY; the other one says nothing.
		{"", "HTTPS_PROXY=P ALL_PROXY=http://127.0.0.1:1", false},
		{"", "HTTP_PROXY=http://127.0.0.1:1 ALL_PROXY=P", false},
		{"-1", "HTTPS_PROXY=http://127.0.0.1:1 ALL_PROXY=P", false},
		{"", "NO_PROXY=other.test ALL_PROXY=P", false},
		// With both spellings set, the upper case one wins, as in net/http.
		{"", "HTTPS_PROXY=P https_proxy=http://127.0.0.1:1", true},
		{"", "ALL_PROXY=P all_proxy=http://127.0.0.1:1", true},
	} {
		for _, scheme := range []string{"http", "socks5"} {
			t.Run(scheme+" "+tc.flag+" "+tc.env, func(t *testing.T) {
				if tc.bothSpellings && runtime.GOOS == "windows" {
					t.Skip("on Windows both spellings are one variable")
				}
				backend, args := tls, []string{"-c", "2", onlyViaProxy}
				if tc.flag == "-1" {
					backend = plain
				}
				if tc.flag != "" {
					args = append(args, tc.flag)
				}
				p := startProxy(t, backend)
				env := strings.ReplaceAll(tc.env, "=P", "="+scheme+"://"+p.addr)
				stdout, stderr, code := hpViaEnv(t, env, args...)
				if code != 0 || !strings.Contains(stdout, "2 requests, 2 ok") {
					t.Errorf("exit %d, stderr %q, output:\n%s\nwant 2 ok", code, stderr, stdout)
				}
				if p.used.Load() != 2 {
					t.Errorf("the proxy saw %d requests; want 2", p.used.Load())
				}
			})
		}
	}
}

// A dead proxy loses the request. It never goes around the proxy.
func TestProxy_DeadProxyIsNotBypassed(t *testing.T) {
	t.Parallel()
	_, tls := backends(t)
	for _, env := range []string{"HTTPS_PROXY=socks5://127.0.0.1:1", "ALL_PROXY=socks5://127.0.0.1:1"} {
		stdout, stderr, code := hpViaEnv(t, env, "-c", "1", directHost+portOf(tls))
		if code != 0 || !strings.Contains(stdout, "1 requests, 0 ok, 1 failed") {
			t.Errorf("%s: exit %d, stderr %q, output:\n%s\nwant 1 failed", env, code, stderr, stdout)
		}
	}
}

// A host in NO_PROXY is reached directly, so hp resolves it and shows its
// address, or says that it does not resolve.
func TestProxy_NoProxy(t *testing.T) {
	t.Parallel()
	_, tls := backends(t)
	p := startProxy(t, tls)
	for _, noProxy := range []string{"NO_PROXY=" + directHost, "no_proxy=*"} {
		stdout, stderr, code := hpViaEnv(t, noProxy+" HTTPS_PROXY=http://"+p.addr, "-c", "1", directHost+portOf(tls))
		if code != 0 || !strings.Contains(stdout, "1 requests, 1 ok") || p.used.Load() != 0 {
			t.Errorf("%s: exit %d, stderr %q, proxy used %d times, output:\n%s\nwant 1 ok and no proxy", noProxy, code, stderr, p.used.Load(), stdout)
		}
		if !strings.Contains(stdout, "127.0.0.1") && !strings.Contains(stdout, "::1") {
			t.Errorf("%s: the header shows no address:\n%s", noProxy, stdout)
		}
	}

	// A label over 63 characters fails in the resolver, before any query.
	long := strings.Repeat("a", 64) + ".test"
	_, stderr, code := hpViaEnv(t, "NO_PROXY=.test HTTPS_PROXY=http://"+p.addr, "-c", "1", long)
	if code != 1 || !strings.Contains(stderr, "cannot resolve") {
		t.Errorf("exit %d, stderr %q; want exit 1, cannot resolve", code, stderr)
	}
}

func TestProxy_HTTP3(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"HTTPS_PROXY=http://127.0.0.1:1", "ALL_PROXY=socks5://127.0.0.1:1"} {
		stdout, stderr, code := hpViaEnv(t, env, "-3", "-d", "-c", "1", onlyViaProxy)
		if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "Error: HTTP/3 cannot go through a proxy, and one is set for hp.test:") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q; want a refusal", env, code, stdout, stderr)
		}
	}
	stdout, stderr, code := hpViaEnv(t, "ALL_PROXY=http://127.0.0.1:1 NO_PROXY="+directHost, "-3", "-c", "1", "-t", "100ms", directHost+":1")
	if code != 0 || !strings.Contains(stdout, "1 requests") {
		t.Errorf("host in NO_PROXY: exit %d, stderr %q; want a run", code, stderr)
	}
}

// -D falls from https, direct here, to http, which has a proxy: from then on
// the address that hp resolved is not where the requests go.
func TestProxy_DowngradeToAProxiedScheme(t *testing.T) {
	t.Parallel()
	plain, _ := backends(t)
	p := startProxy(t, plain)
	stdout, stderr, code := hpViaEnv(t, "HTTP_PROXY=http://"+p.addr, "-D", "-c", "8", directHost+portOf(plain))
	_, after, found := strings.Cut(stdout, "Downgrading to HTTP/1.1")
	if code != 0 || !found || p.used.Load() == 0 {
		t.Fatalf("exit %d, stderr %q, proxy used %d times, output:\n%s\nwant a downgrade through the proxy", code, stderr, p.used.Load(), stdout)
	}
	header, _, _ := strings.Cut(after[strings.Index(after, "HittyPing"):], "\n")
	if strings.Contains(header, "127.0.0.1") || strings.Contains(header, "::1") {
		t.Errorf("the header after the downgrade shows our own address: %q", header)
	}
}

func TestProtocolFlagsExcludeEachOther(t *testing.T) {
	stdout, stderr, code := runHP(t, nil, "-1", "-2", "127.0.0.1:1")
	if code != 1 || !strings.Contains(stderr, "Cannot combine") || stdout != "" {
		t.Errorf("exit %d, stderr %q, stdout %q; want exit 1 before any output", code, stderr, stdout)
	}
}
