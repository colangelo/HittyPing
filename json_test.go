package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

// readJSON parses the output of --json strictly and checks that the lines agree
// with each other.
func readJSON(t *testing.T, stdout string) (requests []jsonRequest, summary jsonSummary) {
	t.Helper()
	strict := func(line string, v any) {
		t.Helper()
		d := json.NewDecoder(strings.NewReader(line))
		d.DisallowUnknownFields()
		if err := d.Decode(v); err != nil {
			t.Fatalf("line %q: %v", line, err)
		}
	}
	if !strings.HasSuffix(stdout, "\n") {
		t.Fatalf("the last line has no end: %q", stdout)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	ok := 0
	for _, line := range lines[:len(lines)-1] {
		var r jsonRequest
		strict(line, &r)
		if _, err := time.Parse(time.RFC3339, r.Time); err != nil || r.Type != "request" || r.Target == "" || r.Protocol == "" {
			t.Errorf("request line %q: %v", line, err)
		}
		if answered := r.MS != nil; answered == (r.Error != "") || answered == (r.Message != "") || answered != (r.Status != 0) {
			t.Errorf("line %q; want ms and status, or else error and message", line)
		}
		if r.MS != nil {
			ok++
			sum := 0.0
			for _, part := range []*float64{r.DNS, r.Connect, r.TLS, r.First} {
				if part != nil {
					sum += *part
				}
			}
			if math.Abs(sum-*r.MS) > 0.01 || r.First == nil {
				t.Errorf("line %q: the parts add up to %.3f", line, sum)
			}
		}
		requests = append(requests, r)
	}
	last := lines[len(lines)-1]
	strict(last, &summary)
	if summary.Type != "summary" || summary.Target == "" {
		t.Errorf("last line %q; want the summary", last)
	}
	if s := summary; s.Requests != len(requests) || s.OK != ok || s.Failed != len(requests)-ok {
		t.Errorf("summary %q after %d requests, %d ok", last, len(requests), ok)
	}
	if all := summary.MinMS != nil && summary.AvgMS != nil && summary.MaxMS != nil; all != (ok > 0) {
		t.Errorf("summary %q with %d ok", last, ok)
	}
	n := 0
	for _, p := range summary.Periods {
		if p.Start != requests[n].Time || (p.State == "up") != (requests[n].MS != nil) {
			t.Errorf("period %+v; its first request is %+v", p, requests[n])
		}
		n += p.Requests
	}
	if n != len(requests) {
		t.Errorf("%d requests in the periods; want %d", n, len(requests))
	}
	return requests, summary
}

// up, up, lost, up: the numbers and the periods. The flags of the bar and of
// the header change nothing, and neither does a terminal.
func TestJSON(t *testing.T) {
	t.Parallel()
	for _, run := range []struct {
		name string
		run  func(*testing.T, []string, ...string) (string, string, int)
		args string
	}{
		{"pipe", runHP, ""},
		{"pipe, other flags", runHP, "-q --legend -b --fail-style dots"},
		{"terminal", runHPInTerminal, ""},
	} {
		t.Run(run.name, func(t *testing.T) {
			t.Parallel()
			var n atomic.Int32
			addr, _ := startTCP(t, "plain", func(http.ResponseWriter, *http.Request) {
				if n.Add(1) == 3 {
					panic(http.ErrAbortHandler) // closes the connection
				}
			})
			// 400 ms apart, so that they arrive in the order of sending.
			args := append(strings.Fields(run.args), "--json", "-1", "-c", "4", "-i", "400ms", addr)
			stdout, stderr, code := run.run(t, nil, args...)
			if code != 0 || stderr != "" {
				t.Errorf("exit %d, stderr %q", code, stderr)
			}
			requests, s := readJSON(t, stdout)
			var outcomes []string
			for _, r := range requests {
				if r.Target != addr || r.Protocol != "HTTP/1.1" {
					t.Errorf("request %+v; want target %s and HTTP/1.1", r, addr)
				}
				outcomes = append(outcomes, r.Error)
			}
			if got := strings.Join(outcomes, ","); got != ",,protocol," {
				t.Errorf("errors %q; want the third request lost", got)
			}
			if s.LossPercent != 25 || len(s.Periods) != 3 || s.Target != addr {
				t.Errorf("summary %+v; want 25%% loss and 3 periods", s)
			}
			if *s.MinMS > *s.AvgMS || *s.AvgMS > *s.MaxMS || *s.MinMS <= 0 {
				t.Errorf("min/avg/max = %v/%v/%v", *s.MinMS, *s.AvgMS, *s.MaxMS)
			}
		})
	}
}

func TestJSON_Silent(t *testing.T) {
	t.Parallel()
	stdout, _, code := runHP(t, nil, "--json", "-Q", "-1", "-c", "2", "-i", "10ms", "127.0.0.1:1")
	if n := strings.Count(stdout, "\n"); code != 0 || n != 2 || strings.Contains(stdout, "summary") {
		t.Errorf("exit %d, output %q; want 2 lines and no summary", code, stdout)
	}
}

func TestJSON_Downgrade(t *testing.T) {
	t.Parallel()
	addr, _ := startTCP(t, "plain", nil)
	stdout, _, _ := runHP(t, nil, "--json", "-D", "-c", "5", "-i", "800ms", addr)
	requests, _ := readJSON(t, stdout)
	var got []string
	for _, r := range requests {
		got = append(got, r.Protocol+" "+r.Error)
	}
	if want := "HTTPS tls,HTTPS tls,HTTPS tls,HTTP/1.1 ,HTTP/1.1 "; strings.Join(got, ",") != want {
		t.Errorf("got %q; want %q", strings.Join(got, ","), want)
	}
}

// startRaw answers each connection with text and closes it.
func startRaw(t *testing.T, text string) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				_, _ = http.ReadRequest(bufio.NewReader(c))
				_, _ = io.WriteString(c, text)
				_ = c.Close()
			}()
		}
	}()
	return l.Addr().String()
}

// startWantsCert starts a TLS server that refuses a client without a certificate.
func startWantsCert(t *testing.T) string {
	t.Helper()
	s := httptest.NewUnstartedServer(nil)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{ClientAuth: tls.RequireAnyClientCert}
	s.StartTLS()
	t.Cleanup(s.Close)
	return s.Listener.Addr().String()
}

// startQUIC starts a server that completes the handshake and closes each connection
// for the given reason.
func startQUIC(t *testing.T, config *quic.Config, reason string) string {
	t.Helper()
	cert := httptest.NewUnstartedServer(nil)
	cert.Config.ErrorLog = log.New(io.Discard, "", 0)
	cert.StartTLS()
	defer cert.Close()
	l, err := quic.ListenAddr("127.0.0.1:0", http3.ConfigureTLSConfig(cert.TLS), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept(context.Background())
			if err != nil {
				return
			}
			_ = c.CloseWithError(0x100, reason)
		}
	}()
	return l.Addr().String()
}

// A message can hold text of the server or the proxy. None of it steers the
// terminal (#32), and a reader of the JSON gets it as it was.
func TestJSON_NoControlCharacters(t *testing.T) {
	t.Parallel()
	var all strings.Builder // every control character that HTTP lets through, and text around them
	for r := rune(1); r < 0xa0; r++ {
		if unicode.IsControl(r) && r != '\n' && r != '\r' {
			all.WriteString(`\` + string(r) + "é")
		}
	}
	text := all.String()
	const raw = "\x9b31m" // the same as one byte, which is not UTF-8
	quicServer := startQUIC(t, nil, text+raw)
	proxy := startRaw(t, "HTTP/1.1 500 "+text+raw+"\r\n\r\n")
	for _, tc := range []struct{ name, env, args string }{
		{"reason of a QUIC close", "A=", "-3 -k " + quicServer},
		{"answer of a proxy", "HTTPS_PROXY=http://" + proxy, onlyViaProxy},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stdout, stderr, code := runHP(t, []string{tc.env}, append(strings.Fields(tc.args), "--json", "-c", "1")...)
			if i := strings.IndexFunc(stdout, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }); i >= 0 || !utf8.ValidString(stdout) {
				t.Errorf("a control character at %d of %q", i, stdout)
			}
			if requests, _ := readJSON(t, stdout); code != 0 || !strings.Contains(requests[0].Message, text) {
				t.Errorf("exit %d, stderr %q, message %q; want %q in it", code, stderr, requests[0].Message, text)
			}
		})
	}

	// The target is in every line, the summary included.
	target := "127.0.0.1:1/?q=\u009b31m"
	stdout, _, _ := runHP(t, nil, "--json", "-1", "-c", "1", target)
	if _, summary := readJSON(t, stdout); summary.Target != target || strings.Contains(stdout, "\u009b") {
		t.Errorf("output %q; want the target %q, escaped", stdout, target)
	}
}

func TestFailureKinds(t *testing.T) {
	t.Parallel()
	refuseAll := &quic.Config{GetConfigForClient: func(*quic.ClientInfo) (*quic.Config, error) { return nil, errors.New("no") }}
	plain, _ := startTCP(t, "plain", nil)
	secure, _ := startTCP(t, "tls", nil)
	h3, _ := startHTTP3(t)
	silent := startSilent(t)
	for _, tc := range []struct {
		name, kind string
		proto      int
		addr       string
		insecure   bool
	}{
		{"closed port", failRefused, protoHTTP1, "127.0.0.1:1", false},
		{"closed port, TLS", failRefused, protoHTTPS, "127.0.0.1:1", false},
		{"no answer", failTimeout, protoHTTP1, silent, false},
		{"no answer in the handshake", failTimeout, protoHTTPS, silent, false},
		{"no QUIC there", failTimeout, protoHTTP3, silent, false},
		{"certificate not trusted", failTLS, protoHTTPS, secure, false},
		{"certificate not trusted, QUIC", failTLS, protoHTTP3, h3, false},
		{"server without TLS", failTLS, protoHTTPS, plain, false},
		{"server wants a certificate", failTLS, protoHTTPS, startWantsCert(t), true},
		{"no HTTP/2", failProtocol, protoHTTP2, secure, true},
		{"not HTTP", failProtocol, protoHTTP1, startRaw(t, "SSH-2.0-x\r\n"), false},
		{"closed without an answer", failProtocol, protoHTTP1, startRaw(t, ""), false},
		{"QUIC closed without an answer", failProtocol, protoHTTP3, startQUIC(t, nil, "not today"), true},
		{"QUIC refused", failRefused, protoHTTP3, startQUIC(t, refuseAll, ""), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			timeout := 20 * time.Second
			if tc.kind == failTimeout {
				timeout = 300 * time.Millisecond
			}
			c := createClient(tc.proto, timeout, tc.insecure)
			if h, ok := c.Transport.(io.Closer); ok {
				defer func() { _ = h.Close() }()
			}
			r := measureRTT(c, getURLForProto(tc.addr, tc.proto), tc.proto)
			wantFailure(t, r.err, tc.kind)
		})
	}

	// These need a network, or the lack of one, so the dial is made up.
	for _, tc := range []struct {
		name, kind string
		err        error
	}{
		{"unknown name", failDNS, &net.DNSError{Err: "no such host", Name: "a.test", IsNotFound: true}},
		{"no answer of the resolver", failDNS, &net.DNSError{Err: "i/o timeout", Name: "a.test", IsTimeout: true}},
		{"no route", failOther, syscall.EHOSTUNREACH},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dial := func(context.Context, string, string) (net.Conn, error) {
				return nil, &net.OpError{Op: "dial", Net: "tcp", Err: tc.err}
			}
			r := measureRTT(&http.Client{Transport: &http.Transport{DialContext: dial}}, "http://a.test", protoHTTP1)
			wantFailure(t, r.err, tc.kind)
		})
	}
}

func wantFailure(t *testing.T, err error, kind string) {
	t.Helper()
	f, ok := errors.AsType[*failure](err)
	if !ok {
		t.Fatalf("error %v (%T); want a *failure", err, err)
	}
	if f.kind != kind {
		t.Errorf("kind %q for %v (%T); want %q", f.kind, f.err, f.err, kind)
	}
	if strings.Contains(f.Error(), "http://") || strings.Contains(f.Error(), "https://") {
		t.Errorf("message %q; want it without the URL", f)
	}
}

// The names are a promise, so each one is in the skill.
func TestSkillDocumentsJSON(t *testing.T) {
	_, section, _ := strings.Cut(skillText, "## JSON for scripts\n")
	section, _, _ = strings.Cut(section, "\n## ")
	names := []string{failDNS, failRefused, failTimeout, failTLS, failProtocol, failOther}
	for _, line := range []any{jsonRequest{}, jsonSummary{}, jsonPeriod{}} {
		for f := range reflect.TypeOf(line).Fields() {
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			names = append(names, name)
		}
	}
	for _, name := range names {
		if !strings.Contains(section, "`"+name+"`") {
			t.Errorf("the skill does not name %q", name)
		}
	}
}
