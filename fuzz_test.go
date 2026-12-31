package main

import (
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

var ansiEscape = regexp.MustCompile(`\x1b\[[^A-Za-z]*[A-Za-z]?`)

func FuzzTruncateToWidth(f *testing.F) {
	f.Add("0/5 ( 0%) lost; 12/30/88ms; last: 20ms", 20)
	f.Add("\x1b[1m42\x1b[0m \x1b[90mms\x1b[0m", 3)
	f.Add("\x1b[12", 1)
	f.Add("", 0)
	f.Add("日本.example", 3)
	f.Fuzz(func(t *testing.T, s string, w int) {
		if !utf8.ValidString(s) {
			return // without its escape codes it can be other characters
		}
		got := truncateToWidth(s, w)
		if w <= 0 {
			if got != reset {
				t.Fatalf("truncateToWidth(%q, %d) = %q; want only a reset", s, w, got)
			}
			return
		}
		body, _ := strings.CutSuffix(got, reset)
		if !strings.HasPrefix(s, body) && !strings.HasPrefix(s, got) {
			t.Fatalf("truncateToWidth(%q, %d) = %q; not a prefix of the input", s, w, got)
		}
		if visible := textWidth(ansiEscape.ReplaceAllString(body, "")); visible > w {
			t.Fatalf("truncateToWidth(%q, %d) = %q; %d columns", s, w, got, visible)
		}
		if textWidth(ansiEscape.ReplaceAllString(s, "")) <= w && got != s {
			t.Fatalf("truncateToWidth(%q, %d) = %q; input fits and must come back unchanged", s, w, got)
		}
	})
}

func FuzzParseTarget(f *testing.F) {
	for _, tc := range targetTests {
		f.Add(tc.arg)
	}
	f.Fuzz(func(t *testing.T, arg string) {
		host, path, err := parseTarget(arg, protoHTTP1)
		if err != nil {
			return
		}
		name := (&target{host: host, path: path}).name()
		// The name goes into the header, the logs and the request line.
		if strings.ContainsFunc(path, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '#' }) || strings.ContainsAny(host, "/?#@ \n\x1b") {
			t.Fatalf("parseTarget(%q) = %q, %q; with a character that does not belong there", arg, host, path)
		}
		req, err := http.NewRequest("HEAD", getURLForProto(name, protoHTTP1), nil)
		if err != nil {
			t.Fatalf("parseTarget(%q) = %q, %q; no request can be made: %v", arg, host, path, err)
		}
		if req.URL.User != nil || req.URL.Hostname() == "" {
			t.Fatalf("parseTarget(%q) = %q, %q; URL %v", arg, host, path, req.URL)
		}
		// What hp shows can be given to hp again.
		if h, p, err := parseTarget(name, protoHTTP1); h != host || p != path || err != nil {
			t.Fatalf("%q gives %q, and that gives %q, %q, %v", arg, name, h, p, err)
		}
	})
}

func FuzzHostname(f *testing.F) {
	f.Add("example.com", "8443")
	f.Add("127.0.0.1", "80")
	f.Add("::1", "443")
	f.Add("", "1")
	f.Fuzz(func(t *testing.T, host, port string) {
		if strings.ContainsAny(host, "[]") || strings.ContainsAny(port, ":[]") {
			t.Skip()
		}
		if got := hostname(net.JoinHostPort(host, port)); got != host {
			t.Fatalf("hostname(%q) = %q; want %q", net.JoinHostPort(host, port), got, host)
		}
		if !strings.Contains(host, ":") {
			if got := hostname(host); got != host {
				t.Fatalf("hostname(%q) = %q; want it unchanged", host, got)
			}
		}
	})
}
