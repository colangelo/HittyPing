package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Protocol levels for downgrade feature
const (
	protoHTTP1 = 0 // Plain HTTP/1.1 (insecure)
	protoHTTPS = 1 // HTTPS (auto-negotiate)
	protoHTTP2 = 2 // HTTP/2 (forced)
	protoHTTP3 = 3 // HTTP/3 (QUIC)
)

var protoNames = map[int]string{
	protoHTTP1: "HTTP/1.1",
	protoHTTPS: "HTTPS",
	protoHTTP2: "HTTP/2",
	protoHTTP3: "HTTP/3",
}

// maxHeaderBytes is how much header hp reads of one answer. The default of the
// libraries is 10 MB, and several requests can wait at once for each target, so a
// server could fill the memory.
const maxHeaderBytes = 256 << 10

// lowerWorkingProto probes each protocol below current, down to minProto,
// and returns the first one that answers, or current when none does.
func lowerWorkingProto(name string, current, minProto int, timeout time.Duration, insecure bool) int {
	for p := current - 1; p >= minProto; p-- {
		if r := measureRTT(createClient(p, timeout, insecure), getURLForProto(name, p), p); r.err == nil {
			return p
		}
	}
	return current
}

// measureRTT sends one request. The error of a result is always a *failure.
func measureRTT(client *http.Client, url string, protoLevel int) result {
	steps := startSteps()
	req, err := http.NewRequestWithContext(steps.trace(), "HEAD", url, nil)
	if err != nil {
		return result{err: &failure{failOther, err}}
	}
	resp, err := client.Do(req)
	rtt := steps.elapsed()
	if err != nil {
		return result{err: steps.failure(err)}
	}
	_ = resp.Body.Close()

	// Check HTTP/2 requirement
	if protoLevel == protoHTTP2 && resp.Proto != "HTTP/2.0" {
		return result{err: &failure{failProtocol, fmt.Errorf("HTTP/2 not negotiated (got %s)", resp.Proto)}}
	}
	return result{rtt: rtt, status: resp.StatusCode, timing: steps.timing(rtt, protoLevel)}
}

// hostname strips the port and IPv6 brackets from a target, leaving the
// name to resolve: "example.com:8443" → "example.com", "[::1]:80" → "::1".
func hostname(target string) string {
	if h, _, err := net.SplitHostPort(target); err == nil {
		return h
	}
	return strings.TrimPrefix(strings.TrimSuffix(target, "]"), "[")
}

func createClient(protoLevel int, timeout time.Duration, insecure bool) *http.Client {
	if protoLevel == protoHTTP3 {
		return newHTTP3Client(timeout, insecure)
	}

	proxy := proxyFunc()
	transport := &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) { return proxy(r.URL) },
		TLSClientConfig: &tls.Config{
			InsecureSkipVerify: insecure,
		},
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: maxHeaderBytes, // also of the answer of a proxy
	}
	if protoLevel == protoHTTP2 {
		transport.ForceAttemptHTTP2 = true
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func getURLForProto(name string, protoLevel int) string {
	if protoLevel == protoHTTP1 {
		return "http://" + name
	}
	return "https://" + name
}
