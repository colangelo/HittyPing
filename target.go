package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// target is what hp watches, and how.
type target struct {
	host  string // as in the URL: with its port, and IPv6 in brackets
	path  string // as in the URL, with the query; "" for the root
	ip    string // what the host resolved to; "" for an address or behind a proxy
	proto int
}

// newTargets reads the targets as they are given on the command line. An error
// means that nothing runs.
func newTargets(args []string, proto int) ([]*target, error) {
	var ts []*target
	given := map[string]bool{}
	for _, arg := range args {
		t, err := newTarget(arg, proto)
		if err != nil {
			return nil, err
		}
		if key := strings.ToLower(t.host) + t.path; given[key] {
			return nil, fmt.Errorf("the target %s is given twice", t.name())
		} else {
			given[key] = true
		}
		ts = append(ts, t)
	}
	return ts, nil
}

// resolveAll looks up all targets at the same time, for limit at most: a resolver
// that does not answer would hold up the start for long. It returns those that have
// an address, and the errors of the others.
func resolveAll(ts []*target, limit time.Duration) (found []*target, errs []error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	results := make([]error, len(ts))
	var wg sync.WaitGroup
	for i, t := range ts {
		wg.Go(func() { results[i] = t.resolve(ctx) })
	}
	wg.Wait()
	for i, err := range results {
		if err != nil {
			errs = append(errs, err)
		} else {
			found = append(found, ts[i])
		}
	}
	return found, errs
}

func newTarget(arg string, proto int) (*target, error) {
	host, path, err := parseTarget(arg, proto)
	if err != nil {
		return nil, err
	}
	if err := checkProxy(getURLForProto(host+path, proto)); err != nil {
		return nil, err
	}
	t := &target{host: host, path: path, proto: proto}

	// QUIC does not go through these proxies. Refuse, as going around a proxy
	// without a word is what somebody who set one does not want.
	if proto == protoHTTP3 && viaProxy(t.url()) {
		return nil, fmt.Errorf("HTTP/3 cannot go through a proxy, and one is set for %s: use -2, or add the host to NO_PROXY to connect directly", hostname(host))
	}
	return t, nil
}

// resolve finds the address of the host.
func (t *target) resolve(ctx context.Context) error {
	name := hostname(t.host)
	// Resolve hostname to IP for display (and validate it exists).
	// Skipped when the requests go through a proxy: the proxy resolves the
	// host (e.g. socks5h), so the local resolver may legitimately fail.
	if net.ParseIP(name) == nil && !viaProxy(t.url()) {
		ips, err := net.DefaultResolver.LookupHost(ctx, name)
		if err != nil {
			return fmt.Errorf("cannot resolve %s: %v", name, err)
		}
		if len(ips) > 0 {
			t.ip = ips[0]
		}
	}
	return nil
}

// shownIP is "" also when a downgrade to plain HTTP has changed the proxy: the
// address is not ours to know then.
func (t *target) shownIP() string {
	if viaProxy(t.url()) {
		return ""
	}
	return t.ip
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
