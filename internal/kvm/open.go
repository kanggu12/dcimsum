package kvm

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"
	"github.com/kanggu12/dcimsum/internal/collect"
)

// Ways a BMC serves its KVM.
const (
	// VNC is plain RFB on a TCP port of the BMC, 5900 unless it was set otherwise.
	VNC = "vnc"
	// WebSocket is RFB inside a websocket at /kvm/0 of the BMC's HTTPS server, as OpenBMC serves it,
	// signed in to with the BMC's account.
	WebSocket = "websocket"
)

// DefaultPort is the port of VNC, which BMCs keep.
const DefaultPort = 5900

// signInTime is how long the sign-in to a BMC's KVM may take, after the connection is made.
const signInTime = 20 * time.Second

// Target is the KVM of one BMC: where it is and how to sign in to it.
type Target struct {
	Way  string
	Host string
	// Port is VNC's TCP port, or the HTTPS port for a websocket.
	Port int
	// Username and Password are the BMC account; VNC uses the password alone.
	Username string
	Password string
	// Dial reaches the BMC, through the access path when it has one; nil is a plain dial.
	Dial collect.Dialer
	// TLS checks the BMC's certificate for a websocket, as Redfish does.
	TLS *tls.Config
}

// Open connects to the KVM and signs in. What comes back is past the sign-in: the BMC waits for
// ClientInit. Its errors are *collect.Error.
func Open(ctx context.Context, t Target) (io.ReadWriteCloser, error) {
	dial := t.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	}
	var conn net.Conn
	var err error
	switch t.Way {
	case VNC:
		conn, err = dial(ctx, "tcp", net.JoinHostPort(t.Host, strconv.Itoa(t.Port)))
		if err != nil {
			return nil, reachErr(err)
		}
	case WebSocket:
		if conn, err = openWebSocket(ctx, t, dial); err != nil {
			return nil, err
		}
	default:
		return nil, collect.Errorf(collect.NotConfigured, "no way of reaching a KVM called %q", t.Way)
	}
	// The sign-in has a time of its own; the console then lasts as long as it is used.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(signInTime))
	password := t.Password
	if t.Way == WebSocket {
		// The websocket was opened signed in; the RFB inside asks for nothing.
		password = ""
	}
	err = SignIn(conn, password)
	if !stop() {
		conn.Close()
		return nil, &collect.Error{Class: collect.Timeout, Detail: "signing in to the BMC's KVM", Err: ctx.Err()}
	}
	if err != nil {
		conn.Close()
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil, &collect.Error{Class: collect.Timeout, Detail: "the BMC's KVM did not finish signing in", Err: err}
		}
		return nil, err
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, nil
}

// openWebSocket opens OpenBMC's KVM: a websocket at /kvm/0, with the account in the request as
// HTTP Basic, which its web server takes in the place of a session.
func openWebSocket(ctx context.Context, t Target, dial collect.Dialer) (net.Conn, error) {
	host := t.Host
	if t.Port != 443 {
		host = net.JoinHostPort(t.Host, strconv.Itoa(t.Port))
	}
	u := url.URL{Scheme: "wss", Host: host, Path: "/kvm/0"}
	tr := &http.Transport{
		// Never through a proxy from the environment, as for Redfish.
		Proxy:               nil,
		DialContext:         dial,
		TLSClientConfig:     t.TLS,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	defer tr.CloseIdleConnections()
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(t.Username+":"+t.Password)))
	c, res, err := websocket.Dial(ctx, u.String(), &websocket.DialOptions{
		// No redirect is followed: the password would go with it.
		HTTPClient:      &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		HTTPHeader:      h,
		Subprotocols:    []string{"binary"},
		CompressionMode: websocket.CompressionDisabled,
	})
	if err != nil {
		if res != nil {
			switch res.StatusCode {
			case http.StatusUnauthorized:
				return nil, collect.Errorf(collect.AuthFailed, "the BMC refused the account for its KVM (HTTP 401)")
			case http.StatusForbidden:
				return nil, collect.Errorf(collect.Permission, "the BMC's account may not use its KVM (HTTP 403)")
			case http.StatusNotFound:
				return nil, collect.Errorf(collect.Unsupported, "the BMC has no KVM at /kvm/0 (HTTP 404)")
			}
			return nil, collect.Errorf(collect.Protocol, "the BMC answered the KVM with HTTP %d", res.StatusCode)
		}
		var ce *collect.Error
		if errors.As(err, &ce) {
			// A certificate that is not the trusted one says so itself.
			return nil, ce
		}
		return nil, reachErr(err)
	}
	return websocket.NetConn(context.WithoutCancel(ctx), c, websocket.MessageBinary), nil
}

// reachErr is a connection that could not be made.
func reachErr(err error) error {
	var ce *collect.Error
	if errors.As(err, &ce) {
		// A jump host's own failure, which names the hop.
		return err
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return &collect.Error{Class: collect.Timeout, Detail: "connecting to the BMC's KVM", Err: err}
	}
	return &collect.Error{Class: collect.Unreachable, Detail: "connecting to the BMC's KVM", Err: err}
}
