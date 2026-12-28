package main

import (
	"fmt"
	"net"
	"strings"
)

// target is the host that hp watches, and how.
type target struct {
	host  string // as in the URL: with its port, and IPv6 in brackets
	ip    string // what the host resolved to; "" for an address or behind a proxy
	proto int
}

// newTarget reads a target as it is given on the command line and resolves it.
func newTarget(arg string, proto int) (*target, error) {
	t := &target{proto: proto}
	t.host = strings.TrimPrefix(strings.TrimPrefix(arg, "https://"), "http://")
	// Check if it's an IPv6 address that needs brackets
	if ip := net.ParseIP(t.host); ip != nil && ip.To4() == nil {
		t.host = "[" + t.host + "]"
	}
	name := hostname(t.host)

	// QUIC does not go through these proxies. Refuse, as going around a proxy
	// without a word is what somebody who set one does not want.
	proxied := viaProxy(t.url())
	if proxied && proto == protoHTTP3 {
		return nil, fmt.Errorf("HTTP/3 cannot go through a proxy, and one is set for %s: use -2, or add the host to NO_PROXY to connect directly", name)
	}

	// Resolve hostname to IP for display (and validate it exists).
	// Skipped when the requests go through a proxy: the proxy resolves the
	// host (e.g. socks5h), so the local resolver may legitimately fail.
	if net.ParseIP(name) == nil && !proxied {
		ips, err := net.LookupHost(name)
		if err != nil {
			return nil, fmt.Errorf("cannot resolve %s: %v", name, err)
		}
		if len(ips) > 0 {
			t.ip = ips[0]
		}
	}
	return t, nil
}

func (t *target) url() string { return getURLForProto(t.host, t.proto) }
