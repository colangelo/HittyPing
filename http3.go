package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"time"

	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/http3"
)

func newHTTP3Client(timeout time.Duration, insecure bool) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http3.Transport{
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: insecure,
			},
			Dial:                   dialQUIC,
			MaxResponseHeaderBytes: maxHeaderBytes,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// dialQUIC connects from a socket bound to this machine's address on the way to
// addr. The default is a socket on every address, and then macOS may pick a port
// that another program holds on one of them. The answers go to that program, and
// a host that is up looks lost.
func dialQUIC(ctx context.Context, addr string, tlsCfg *tls.Config, cfg *quic.Config) (*quic.Conn, error) {
	remote, err := resolveUDP(ctx, addr)
	if err != nil {
		return nil, err
	}
	// Connecting a UDP socket sends nothing. It asks for the route.
	route, err := net.DialUDP("udp", nil, remote)
	if err != nil {
		return nil, err
	}
	local := route.LocalAddr().(*net.UDPAddr)
	_ = route.Close()

	udp, err := net.ListenUDP("udp", &net.UDPAddr{IP: local.IP, Zone: local.Zone})
	if err != nil {
		return nil, err
	}
	transport := &quic.Transport{Conn: udp}
	closeAll := func() {
		_ = transport.Close()
		_ = udp.Close()
	}
	conn, err := transport.DialEarly(ctx, remote, tlsCfg, cfg)
	if err != nil {
		closeAll()
		return nil, err
	}
	context.AfterFunc(conn.Context(), closeAll)
	return conn, nil
}

// resolveUDP picks the first IPv4 address, or else the first one, as
// net.ResolveUDPAddr does, which takes no context.
func resolveUDP(ctx context.Context, addr string) (*net.UDPAddr, error) {
	host, service, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	port, err := net.DefaultResolver.LookupPort(ctx, "udp", service)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, err
	}
	ip := ips[0]
	for _, a := range ips {
		if a.IP.To4() != nil {
			ip = a
			break
		}
	}
	return &net.UDPAddr{IP: ip.IP, Port: port, Zone: ip.Zone}, nil
}
