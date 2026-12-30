package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// A header over the limit loses the request: a server could fill the memory with
// it (#33). One of 200 KB, far more than sites send, is still an answer.
func TestHeaderLimit(t *testing.T) {
	t.Parallel()
	for _, kb := range []int{200, 300} {
		big := strings.Repeat("a", kb<<10)
		handler := func(w http.ResponseWriter, _ *http.Request) { w.Header().Set("X-Big", big) }
		for _, tc := range []struct {
			proto int
			addr  func(*testing.T) string
		}{
			{protoHTTP1, func(t *testing.T) string { addr, _ := startTCP(t, "plain", handler); return addr }},
			{protoHTTPS, func(t *testing.T) string { addr, _ := startTCP(t, "tls", handler); return addr }},
			{protoHTTP2, func(t *testing.T) string { addr, _ := startTCP(t, "tls+h2", handler); return addr }},
			{protoHTTP3, func(t *testing.T) string { addr, _ := startHTTP3Handler(t, handler); return addr }},
		} {
			t.Run(fmt.Sprintf("%s %d KB", protoNames[tc.proto], kb), func(t *testing.T) {
				t.Parallel()
				c := createClient(tc.proto, 20*time.Second, true)
				if h, ok := c.Transport.(io.Closer); ok {
					defer func() { _ = h.Close() }()
				}
				r := measureRTT(c, getURLForProto(tc.addr(t), tc.proto), tc.proto)
				if kb < 256 {
					if r.err != nil || r.status != http.StatusOK {
						t.Errorf("status %d, error %v; want an answer", r.status, r.err)
					}
					return
				}
				wantFailure(t, r.err, failProtocol)
			})
		}

		// What a proxy answers to CONNECT. Up to the limit hp reads its status.
		t.Run(fmt.Sprintf("proxy %d KB", kb), func(t *testing.T) {
			t.Parallel()
			proxy := startRaw(t, "HTTP/1.1 500 not today\r\nX-Big: "+big+"\r\n\r\n")
			stdout, stderr, code := runHP(t, []string{"HTTPS_PROXY=http://" + proxy}, "--json", "-c", "1", onlyViaProxy)
			requests, _ := readJSON(t, stdout)
			if code != 0 || len(requests) != 1 || requests[0].Error != failOther || (requests[0].Message == "not today") != (kb < 256) {
				t.Errorf("exit %d, stderr %q, output:\n%s", code, stderr, stdout)
			}
		})
	}
}
