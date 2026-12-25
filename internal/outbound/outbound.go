// Package outbound is how dcimsum connects to what an admin names by address: the services alerts
// go to and the identity providers people sign in with.
package outbound

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// An admin types the address, and this server connects to it from where it stands. A server room
// has its own chat, mail and directory servers, so private networks are open. Closed are the addresses that
// mean "this host": what listens only there (a database, a container engine, an admin page)
// trusts whoever can reach it, and the admin of a web page is not the admin of the host it runs
// on. Also closed are link-local addresses, where the clouds answer with the credentials of the
// machine, and the few other addresses they use for the same.
//
// The address is checked when the connection is made, on the number the name turned out to be,
// so that a name that resolves differently the second time gains nothing. Redirects are not
// followed for the same reason. The person who starts the server can open the host itself, for a
// mail relay beside it (--allow-this-host); link-local stays closed.

// closed are the addresses that are not link-local and still give away a cloud machine's
// credentials or settings: AWS over IPv6, those of a pod in its Kubernetes, Google over IPv6, Alibaba, Oracle and Azure.
var closed = []netip.Addr{
	netip.MustParseAddr("fd00:ec2::254"), netip.MustParseAddr("fd00:ec2::23"), netip.MustParseAddr("fd20:ce::254"), netip.MustParseAddr("100.100.100.200"),
	netip.MustParseAddr("192.0.0.192"), netip.MustParseAddr("168.63.129.16"),
}

// nat64 holds IPv4 addresses inside IPv6 ones; a gateway turns them back.
var nat64 = netip.MustParsePrefix("64:ff9b::/96")

// thisNetwork is 0.0.0.0/8, which Linux takes for the host itself.
var thisNetwork = netip.MustParsePrefix("0.0.0.0/8")

// AddressError is an address that nothing is sent to.
type AddressError struct{ says string }

func (e *AddressError) Error() string { return e.says }

// checkIP says why an address is closed, nil when it is open.
func checkIP(ip netip.Addr, thisHost bool) error {
	ip = ip.Unmap().WithZone("")
	if nat64.Contains(ip) {
		b := ip.As16()
		ip = netip.AddrFrom4([4]byte(b[12:]))
	}
	switch {
	case ip.IsLoopback(), ip.IsUnspecified(), thisNetwork.Contains(ip):
		if thisHost {
			return nil
		}
		return &AddressError{fmt.Sprintf("%s is this server itself, and nothing is sent there", ip)}
	case ip.IsLinkLocalUnicast():
		return &AddressError{fmt.Sprintf("%s is a link-local address, and nothing is sent there", ip)}
	case ip.IsMulticast(), ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
		return &AddressError{fmt.Sprintf("%s is not the address of one server", ip)}
	}
	for _, c := range closed {
		if ip == c {
			return &AddressError{fmt.Sprintf("%s is where a cloud keeps a machine's credentials, and nothing is sent there", ip)}
		}
	}
	return nil
}

// CheckURL says what is wrong with an address as far as can be told without connecting:
// its form, and a closed address written as a number. A name is checked when it is connected to.
func CheckURL(address string, thisHost bool) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil {
		// The error repeats the address, which is a secret.
		return nil, &AddressError{"this is not an address"}
	}
	if (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" {
		return nil, &AddressError{"the address has to start with https:// or http:// and name a server"}
	}
	return u, CheckHost(u.Hostname(), thisHost)
}

// CheckHost is checkIP for a host that is written as a number; a name is nil. "localhost" is
// refused at once, as it can only ever mean one thing.
func CheckHost(host string, thisHost bool) error {
	if h := strings.ToLower(strings.TrimSuffix(host, ".")); h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return checkIP(netip.AddrFrom4([4]byte{127, 0, 0, 1}), thisHost)
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return checkIP(ip, thisHost)
	}
	return nil
}

// Dialer connects to the open addresses.
func Dialer(thisHost bool) ContextDialer {
	return Any(&net.Dialer{Timeout: ConnectWait, Control: func(_, address string, _ syscall.RawConn) error {
		ap, err := netip.ParseAddrPort(address)
		if err != nil {
			return err
		}
		return checkIP(ap.Addr(), thisHost)
	}})
}

// ConnectWait is how long a connection may take to be made.
const ConnectWait = 10 * time.Second

// Transport is how web services are reached: by the dialer above, or through the proxy that the
// server was started with (HTTPS_PROXY), as a server room often has no other way out. The proxy
// is the host's own setting and may be on the host itself.
func Transport(tlsConfig *tls.Config, thisHost bool) *http.Transport {
	var proxies sync.Map
	guarded, open := Dialer(thisHost), &net.Dialer{Timeout: ConnectWait}
	return &http.Transport{
		Proxy: func(r *http.Request) (*url.URL, error) {
			p, err := http.ProxyFromEnvironment(r)
			if p != nil {
				proxies.Store(hostPort(p), true)
			}
			return p, err
		},
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if _, ok := proxies.Load(addr); ok {
				return open.DialContext(ctx, network, addr)
			}
			return guarded.DialContext(ctx, network, addr)
		},
		TLSClientConfig:     tlsConfig,
		TLSHandshakeTimeout: ConnectWait,
		ForceAttemptHTTP2:   true,
		// A request now and then: no connection is kept for the next one.
		DisableKeepAlives: true,
	}
}

// hostPort is a proxy's address as the transport dials it.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// Refused tells whether err is an address that nothing is sent to.
func Refused(err error) (*AddressError, bool) {
	var e *AddressError
	return e, errors.As(err, &e)
}
