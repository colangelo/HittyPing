package main

import (
	"cmp"
	"net/url"
	"os"
	"strings"

	"golang.org/x/net/http/httpproxy"
)

// proxyFunc returns the proxy for a URL as http.ProxyFromEnvironment does
// (HTTPS_PROXY, HTTP_PROXY, NO_PROXY, never for a loopback address), plus
// ALL_PROXY for a scheme whose own variable is not set. The variables are read
// here and not by httpproxy.FromEnvironment, which prefers the lower case names
// in x/net 0.65, while net/http prefers the upper case ones.
func proxyFunc() func(*url.URL) (*url.URL, error) {
	env := func(name string) string {
		return cmp.Or(os.Getenv(name), os.Getenv(strings.ToLower(name)))
	}
	all := env("ALL_PROXY")
	cfg := httpproxy.Config{
		HTTPProxy:  cmp.Or(env("HTTP_PROXY"), all),
		HTTPSProxy: cmp.Or(env("HTTPS_PROXY"), all),
		NoProxy:    env("NO_PROXY"),
		CGI:        os.Getenv("REQUEST_METHOD") != "",
	}
	return cfg.ProxyFunc()
}

// viaProxy reports whether requests to target do not go to its host directly.
// An error counts as well: such a request fails, it does not go around the proxy.
func viaProxy(target string) bool {
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	proxy, err := proxyFunc()(u)
	return proxy != nil || err != nil
}
