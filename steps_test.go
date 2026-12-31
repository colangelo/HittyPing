package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/quic-go/quic-go/http3"
	"golang.org/x/net/dns/dnsmessage"
)

// The delays of the steps are all different, so a part that is taken for
// another one shows.
const (
	dnsDelay       = 40 * time.Millisecond
	connectDelay   = 70 * time.Millisecond
	tlsDelay       = 100 * time.Millisecond
	firstByteDelay = 130 * time.Millisecond
)

// slowResolver answers every name with 127.0.0.1, late.
func slowResolver(t *testing.T) *net.Resolver { return fakeResolver(t, dnsDelay, false) }

// fakeResolver answers every name with 127.0.0.1, and with ::1 as well if both.
func fakeResolver(t *testing.T, delay time.Duration, both bool) *net.Resolver {
	t.Helper()
	return resolverAt(startDNS(t, delay, both))
}

// resolverAt asks the DNS server at addr.
func resolverAt(addr string) *net.Resolver {
	return &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "udp", addr)
	}}
}

func startDNS(t *testing.T, delay time.Duration, both bool) (addr string) {
	t.Helper()
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = udp.Close() })
	go func() {
		buf := make([]byte, 1500)
		for {
			n, from, err := udp.ReadFrom(buf)
			if err != nil {
				return
			}
			var m dnsmessage.Message
			if err := m.Unpack(buf[:n]); err != nil || len(m.Questions) != 1 {
				continue
			}
			q := m.Questions[0]
			answer := dnsmessage.Message{Header: dnsmessage.Header{ID: m.ID, Response: true, RecursionAvailable: true}, Questions: m.Questions}
			if q.Type == dnsmessage.TypeA {
				answer.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
					Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
				}}
			}
			if q.Type == dnsmessage.TypeAAAA && both {
				answer.Answers = []dnsmessage.Resource{{
					Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
					Body:   &dnsmessage.AAAAResource{AAAA: [16]byte{15: 1}},
				}}
			}
			out, err := answer.Pack()
			if err != nil {
				continue
			}
			go func() { wait(delay); _, _ = udp.WriteTo(out, from) }()
		}
	}()
	return udp.LocalAddr().String()
}

// startSlow starts a server that is late in the TLS handshake and in its answer.
func startSlow(t *testing.T, proto int) (port string) {
	t.Helper()
	h := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { wait(firstByteDelay) })
	s := httptest.NewUnstartedServer(h)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	if proto == protoHTTP1 {
		s.Start()
		t.Cleanup(s.Close)
		return portOf(s.Listener.Addr().String())
	}
	s.EnableHTTP2 = true
	s.TLS = &tls.Config{GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		wait(tlsDelay)
		return nil, nil
	}}
	s.StartTLS()
	t.Cleanup(s.Close)
	if proto != protoHTTP3 {
		return portOf(s.Listener.Addr().String())
	}
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h3 := &http3.Server{TLSConfig: http3.ConfigureTLSConfig(s.TLS), Handler: h}
	go func() { _ = h3.Serve(udp) }()
	t.Cleanup(func() { _ = h3.Close(); _ = udp.Close() })
	return portOf(udp.LocalAddr().String())
}

// Each part has at least the delay of its step, and together they are the whole.
// So no part can have time of another one, whatever the speed of the machine.
// Not parallel: it changes the resolver of the process.
func TestTiming_KnownDelays(t *testing.T) {
	old := net.DefaultResolver
	net.DefaultResolver = slowResolver(t)
	defer func() { net.DefaultResolver = old }()
	const none = time.Duration(-1)
	for _, tc := range []struct {
		name                         string
		host                         string
		proto                        int
		dns, connect, tls, firstByte time.Duration
	}{
		{"HTTP/1.1", "slow.test.", protoHTTP1, dnsDelay, connectDelay, none, firstByteDelay},
		{"HTTPS", "slow.test.", protoHTTPS, dnsDelay, connectDelay, tlsDelay, firstByteDelay},
		{"HTTP/2", "slow.test.", protoHTTP2, dnsDelay, connectDelay, tlsDelay, firstByteDelay},
		{"HTTP/3", "slow.test.", protoHTTP3, dnsDelay, none, tlsDelay, firstByteDelay},
		{"HTTPS, address", "127.0.0.1", protoHTTPS, none, connectDelay, tlsDelay, firstByteDelay},
		{"HTTP/3, address", "127.0.0.1", protoHTTP3, none, none, tlsDelay, firstByteDelay},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := createClient(tc.proto, 20*time.Second, true)
			switch tr := c.Transport.(type) {
			case *http.Transport:
				d := net.Dialer{ControlContext: func(context.Context, string, string, syscall.RawConn) error {
					wait(connectDelay)
					return nil
				}}
				tr.DialContext = d.DialContext
			case io.Closer:
				defer func() { _ = tr.Close() }()
			}
			r := measureRTT(c, getURLForProto(tc.host+startSlow(t, tc.proto), tc.proto), tc.proto)
			if r.err != nil {
				t.Fatal(r.err)
			}
			got := r.timing
			for _, part := range []struct {
				name      string
				got, want time.Duration
			}{{"dns", got.dns, tc.dns}, {"connect", got.connect, tc.connect}, {"tls", got.tls, tc.tls}, {"first byte", got.firstByte, tc.firstByte}} {
				if part.want == none && part.got != 0 || part.want != none && part.got < part.want {
					t.Errorf("%s took %v; want at least %v (%v: no such step), of %+v", part.name, part.got, part.want, none, got)
				}
			}
			if sum := got.dns + got.connect + got.tls + got.firstByte; (sum - r.rtt).Abs() > time.Millisecond {
				t.Errorf("the parts add up to %v, the whole is %v", sum, r.rtt)
			}
		})
	}
}

// The line of --timing names just the steps that happened.
func TestTiming_Summary(t *testing.T) {
	t.Parallel()
	plain, _ := startTCP(t, "plain", nil)
	secure, _ := startTCP(t, "tls", nil)
	h3, _ := startHTTP3(t)
	p := startProxy(t, secure)
	for _, tc := range []struct{ args, env, want string }{
		{"-1 " + plain, "", "average connect/first byte = N/N ms"},
		{"-1 " + directHost + portOf(plain), "", "average dns/connect/first byte = N/N/N ms"},
		{secure, "", "average connect/tls/first byte = N/N/N ms"},
		{"-3 " + h3, "", "average quic handshake/first byte = N/N ms"},
		{onlyViaProxy, "HTTPS_PROXY=http://" + p.addr, "average connect/tls/first byte = N/N/N ms"},
	} {
		t.Run(tc.args, func(t *testing.T) {
			t.Parallel()
			args := append([]string{"-k", "-c", "2", "-i", "10ms"}, strings.Fields(tc.args)...)
			for flag, want := range map[string]int{"--timing": 1, "--quiet": 0} {
				stdout, stderr, code := runHP(t, strings.Fields(tc.env), append(args, flag)...)
				stdout = regexp.MustCompile(`\d+\.\d\b`).ReplaceAllString(stdout, "N")
				if code != 0 || strings.Count(stdout, "ms\n"+tc.want+"\n") != want || strings.Count(stdout, "average") != want {
					t.Errorf("%s: exit %d, stderr %q, output:\n%s\nwant %d times %q after the round-trip line", flag, code, stderr, stdout, want, tc.want)
				}
			}
		})
	}

	stdout, _, _ := runHP(t, nil, "--timing", "-1", "-c", "2", "-i", "10ms", "127.0.0.1:1")
	if strings.Contains(stdout, "average") {
		t.Errorf("no answer, but an average:\n%s", stdout)
	}
}

// Two answers and a lost request: the summary has the average of the answers,
// and --json has each part under its own name.
func TestTiming_AverageAndNames(t *testing.T) {
	ms := func(dns, connect, tls, firstByte time.Duration) result {
		m := time.Millisecond
		return result{rtt: (dns + connect + tls + firstByte) * m, timing: timing{dns * m, connect * m, tls * m, firstByte * m}}
	}
	s := &stats{min: time.Hour, showTiming: true}
	for _, r := range []result{ms(1, 10, 20, 40), {err: errTimeout}, ms(2, 13, 24, 45)} {
		recordResult(s, r)
	}
	if out := captureStdout(t, func() { printFinal("a.test", s) }); !strings.Contains(out, "\naverage dns/connect/tls/first byte = 1.5/11.5/22.0/42.5 ms\n") {
		t.Errorf("summary:\n%s", out)
	}

	var line strings.Builder
	v := &jsonView{out: json.NewEncoder(&line)}
	v.result(&watch{target: &target{host: "a.test"}, stats: s}, ms(1, 10, 20, 40))
	if want := `"ms":71,"dns_ms":1,"connect_ms":10,"tls_ms":20,"first_byte_ms":40}`; !strings.Contains(line.String(), want) {
		t.Errorf("line %s; want %s", line.String(), want)
	}
}
