package main

import (
	"errors"
	"fmt"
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
//
// Where the proxy of an unreadable variable would be used, the error is an
// *unreadableProxy. httpproxy drops such a value, and then the request would go
// around the proxy.
func proxyFunc() func(*url.URL) (*url.URL, error) {
	unreadable := map[string]string{} // the variable, for a scheme
	proxy := func(scheme string, names ...string) string {
		name, value := proxyVar(names...)
		if value != "" && !isProxyURL(value) {
			unreadable[scheme] = name
			return "http://unreadable.invalid" // so that NO_PROXY has its say
		}
		return value
	}
	_, noProxy := proxyVar("NO_PROXY")
	cfg := httpproxy.Config{
		HTTPProxy:  proxy("http", "HTTP_PROXY", "ALL_PROXY"),
		HTTPSProxy: proxy("https", "HTTPS_PROXY", "ALL_PROXY"),
		NoProxy:    noProxy,
		CGI:        os.Getenv("REQUEST_METHOD") != "",
	}
	find := cfg.ProxyFunc()
	return func(u *url.URL) (*url.URL, error) {
		found, err := find(u)
		if name := unreadable[u.Scheme]; found != nil && name != "" {
			return nil, &unreadableProxy{name}
		}
		return found, err
	}
}

// proxyVar returns the first of the variables that is set, in upper or lower case.
func proxyVar(names ...string) (name, value string) {
	for _, upper := range names {
		for _, name := range []string{upper, strings.ToLower(upper)} {
			if value := os.Getenv(name); value != "" {
				return name, value
			}
		}
	}
	return "", ""
}

// isProxyURL reports whether httpproxy can read value, which may lack the
// scheme, and finds a host in it.
func isProxyURL(value string) bool {
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	u, err := url.Parse(value)
	return err == nil && u.Hostname() != ""
}

// unreadableProxy says which variable is wrong. It does not show the value, which
// can hold a password.
type unreadableProxy struct{ name string }

func (e *unreadableProxy) Error() string {
	return fmt.Sprintf("cannot read the proxy in %s: want http://host:port or socks5://host:port, with %%25 for a %% in the password", e.name)
}

// checkProxy refuses a target whose proxy cannot be read: no request would get
// there, and none may go around the proxy.
func checkProxy(target string) error {
	u, err := url.Parse(target)
	if err != nil {
		return err
	}
	_, err = proxyFunc()(u)
	if e, ok := errors.AsType[*unreadableProxy](err); ok {
		return e
	}
	return nil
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
