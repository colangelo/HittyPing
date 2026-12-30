package main

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// target is what hp watches, and how.
type target struct {
	host  string // as in the URL: with its port, and IPv6 in brackets
	path  string // as in the URL, with the query; "" for the root
	ip    string // what the host resolved to; "" for an address or behind a proxy
	proto int
}

// newTarget reads a target as it is given on the command line and resolves it.
func newTarget(arg string, proto int) (*target, error) {
	host, path, err := parseTarget(arg, proto)
	if err != nil {
		return nil, err
	}
	if err := checkProxy(getURLForProto(host+path, proto)); err != nil {
		return nil, err
	}
	t := &target{host: host, path: path, proto: proto}
	name := hostname(host)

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

// name is how the output calls the target: its URL without the scheme.
func (t *target) name() string { return t.host + t.path }

func (t *target) url() string { return getURLForProto(t.name(), t.proto) }

// parseTarget splits a target into the host and the path with the query, both
// as they go into the URL. The scheme comes from the flags: one in the target
// is accepted when it says the same, and https:// always.
func parseTarget(arg string, proto int) (host, path string, err error) {
	rest := arg
	if scheme, after, ok := strings.Cut(arg, "://"); ok && !strings.ContainsAny(scheme, "/?#") {
		switch rest = after; strings.ToLower(scheme) {
		case "https":
		case "http":
			if proto != protoHTTP1 {
				return "", "", fmt.Errorf("for http:// use -1: hp -1 %s", rest)
			}
		default:
			return "", "", fmt.Errorf("hp speaks only HTTP and HTTPS, not %s://", scheme)
		}
	}
	host = rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host, path = rest[:i], rest[i:]
	}
	if strings.Contains(host, "@") { // the output would show the password
		return "", "", errors.New("a user name or password in the target is not supported")
	}
	if ip := net.ParseIP(host); ip != nil && ip.To4() == nil {
		host = "[" + host + "]"
	}
	host = strings.TrimRight(host, ":") // an empty port
	u, err := url.Parse("https://" + host + path)
	if err != nil {
		if e, ok := errors.AsType[*url.Error](err); ok {
			err = e.Err
		}
		return "", "", fmt.Errorf("cannot read the target %q: %v", arg, err)
	}
	if u.Hostname() == "" {
		return "", "", fmt.Errorf("no host in the target %q", arg)
	}
	path = u.EscapedPath()
	if u.RawQuery != "" {
		path += "?" + strings.ReplaceAll(u.RawQuery, " ", "%20")
	}
	if path == "/" { // what a browser adds
		path = ""
	}
	return host, path, nil
}
