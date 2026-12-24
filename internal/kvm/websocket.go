//go:build !js

package kvm

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/coder/websocket"

	"github.com/kanggu12/dcimsum/internal/collect"
)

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
