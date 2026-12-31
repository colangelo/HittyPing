package main

import (
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

// targetTests are also the seeds of FuzzParseTarget.
var targetTests = []struct {
	arg, host, path string
	err             string // in the error; "" means that the target is fine
}{
	{arg: "example.com", host: "example.com"},
	{arg: "example.com:8443", host: "example.com:8443"},
	{arg: "192.0.2.1", host: "192.0.2.1"},
	{arg: "192.0.2.1:80", host: "192.0.2.1:80"},
	{arg: "2001:db8::1", host: "[2001:db8::1]"},
	{arg: "[2001:db8::1]", host: "[2001:db8::1]"},
	{arg: "[2001:db8::1]:8443", host: "[2001:db8::1]:8443"},
	{arg: "bücher.example", host: "bücher.example"},

	{arg: "example.com/health", host: "example.com", path: "/health"},
	{arg: "example.com:8443/api/v1/", host: "example.com:8443", path: "/api/v1/"},
	{arg: "2001:db8::1/health", host: "[2001:db8::1]", path: "/health"},
	{arg: "[2001:db8::1]:80/health", host: "[2001:db8::1]:80", path: "/health"},
	{arg: "example.com/", host: "example.com"}, // as a browser copies it
	{arg: "example.com//", host: "example.com", path: "//"},

	{arg: "example.com/a?b=c&d=e/f", host: "example.com", path: "/a?b=c&d=e/f"},
	{arg: "example.com?b=c", host: "example.com", path: "?b=c"},
	{arg: "example.com/?b=c", host: "example.com", path: "/?b=c"},
	{arg: "example.com/?to=http://other.example", host: "example.com", path: "/?to=http://other.example"},
	{arg: "example.com/a%2Fb", host: "example.com", path: "/a%2Fb"},
	{arg: "example.com/a b?c d", host: "example.com", path: "/a%20b?c%20d"},
	{arg: "example.com/ü", host: "example.com", path: "/%C3%BC"},
	{arg: "example.com/a#part", host: "example.com", path: "/a"},
	{arg: "example.com#part", host: "example.com"},

	{arg: "https://example.com/a", host: "example.com", path: "/a"},
	{arg: "https://example.com:/a", host: "example.com", path: "/a"}, // an empty port
	{arg: "2001:db8::", host: "[2001:db8::]"},
	{arg: "HTTPS://example.com", host: "example.com"},
	{arg: "http://example.com/a", err: "for http:// use -1: hp -1 example.com/a"},
	{arg: "HTTP://example.com", err: "for http:// use -1: hp -1 example.com"},
	{arg: "ftp://example.com", err: "hp speaks only HTTP and HTTPS, not ftp://"},

	{arg: "", err: `no host in the target ""`},
	{arg: "/health", err: "no host"},
	{arg: "https://", err: "no host"},
	{arg: ":443", err: "no host"},
	{arg: "example.com:x", err: `cannot read the target "example.com:x": invalid port`},
	{arg: "exam ple.com", err: "cannot read the target"},
	{arg: "example.com/%zz", err: "invalid URL escape"},
	{arg: "example.com/a\x1b[2J", err: "invalid control character"},
	{arg: "[2001:db8::1", err: "cannot read the target"},
	{arg: "me:secret@example.com/a", err: "a user name or password in the target is not supported"},
}

func TestParseTarget(t *testing.T) {
	for _, tc := range targetTests {
		host, path, err := parseTarget(tc.arg, protoHTTPS)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: %q, %q, error %v; want %q", tc.arg, host, path, err, tc.err)
			} else if strings.Contains(err.Error(), "secret") {
				t.Errorf("%q: the error %q shows the password", tc.arg, err)
			}
			continue
		}
		if host != tc.host || path != tc.path || err != nil {
			t.Errorf("%q: %q, %q, error %v; want %q, %q", tc.arg, host, path, err, tc.host, tc.path)
		}
	}

	// With -1 the scheme of the target may be either.
	for _, scheme := range []string{"http://", "https://", ""} {
		if host, path, err := parseTarget(scheme+"example.com/a", protoHTTP1); host != "example.com" || path != "/a" || err != nil {
			t.Errorf("-1 %s: %q, %q, %v", scheme, host, path, err)
		}
	}
}

// The path arrives at the server in every protocol, after a downgrade as well,
// and all of the output names it.
func TestPath(t *testing.T) {
	t.Parallel()
	const path = "/health/a%2Fb?full=1&x=%20"
	for _, tc := range []struct{ flags, server string }{
		{"-1", "plain"}, {"-k", "tls"}, {"-2 -k", "tls+h2"}, {"-3 -k", "h3"}, {"-D", "plain"},
	} {
		t.Run(tc.flags, func(t *testing.T) {
			t.Parallel()
			var addr string
			var got *seen
			if tc.server == "h3" {
				addr, got = startHTTP3(t)
			} else {
				addr, got = startTCP(t, tc.server, nil)
			}
			args := append(strings.Fields(tc.flags), "-c", "5", "-i", "300ms", addr+path)
			stdout, stderr, code := runHP(t, nil, args...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			for _, want := range []string{") " + addr + path + " (", "--- " + addr + path + " hp statistics ---"} {
				if !strings.Contains(stdout, want) {
					t.Errorf("no %q in\n%s", want, stdout)
				}
			}
			got.mu.Lock()
			defer got.mu.Unlock()
			if len(got.requests) == 0 {
				t.Error("the server saw no request")
			}
			for _, r := range got.requests {
				if r.RequestURI != path || r.Host != addr {
					t.Errorf("the server was asked for %q on %q; want %q on %q", r.RequestURI, r.Host, path, addr)
				}
			}
		})
	}
}

// An answer is an answer to the bar, whatever its status. --json tells them apart.
func TestJSON_StatusAndPath(t *testing.T) {
	t.Parallel()
	addr, _ := startTCP(t, "plain", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	for target, status := range map[string]int{addr: 200, addr + "/health": 503} {
		stdout, _, code := runHP(t, nil, "--json", "-1", "-c", "1", target)
		requests, s := readJSON(t, stdout)
		if r := requests[0]; code != 0 || r.Status != status || r.Target != target || s.Target != target || s.OK != 1 {
			t.Errorf("exit %d, request %+v, summary %+v; want target %s, status %d and 1 ok", code, r, s, target, status)
		}
	}
}

// A resolver that does not answer costs the start the limit, and a target that needs no
// lookup runs (#43). Not parallel: it changes the resolver of the process.
func TestResolveAll_SilentResolver(t *testing.T) {
	silent, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	old := net.DefaultResolver
	defer func() { net.DefaultResolver = old }()
	net.DefaultResolver = resolverAt(silent.LocalAddr().String())
	start := time.Now()
	found, errs := resolveAll([]*target{{host: "one.test", proto: protoHTTPS}, {host: "127.0.0.1", proto: protoHTTPS}}, 100*time.Millisecond)
	// Without the limit it takes 5 s and more.
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("took %v; want about 100 ms", took)
	}
	if len(found) != 1 || found[0].host != "127.0.0.1" || len(errs) != 1 || !strings.HasPrefix(errs[0].Error(), "cannot resolve one.test: ") {
		t.Errorf("found %d, errors %v; want 127.0.0.1, and one.test not resolved", len(found), errs)
	}
}

func init() {
	scripts["ask-resolver"] = func() {
		net.DefaultResolver = resolverAt(os.Getenv("HP_TEST_RESOLVER"))
		main()
	}
}

// The first lookup of a name can take longer than a short -t. That is not a name
// that does not resolve.
func TestShortTimeout_SlowFirstLookup(t *testing.T) {
	t.Parallel()
	env := []string{"HP_TEST_SCRIPT=ask-resolver", "HP_TEST_RESOLVER=" + startDNS(t, 300*time.Millisecond, false)}
	stdout, stderr, code := runHP(t, env, "-1", "-c", "1", "-t", "100ms", "slow.test.:1")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "[127.0.0.1]") || !strings.Contains(stdout, "1 requests,") {
		t.Errorf("exit %d, stderr %q, output:\n%s\nwant a run with 127.0.0.1", code, stderr, stdout)
	}
}
