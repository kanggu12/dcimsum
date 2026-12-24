package kvm

import (
	"context"
	"net"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/outbound"
)

// openWebSocket has no way to a BMC from inside a browser.
func openWebSocket(ctx context.Context, _ Target, _ collect.Dialer) (net.Conn, error) {
	return nil, outbound.NoWay(ctx)
}
