package outbound

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
)

// The server of the demo runs in a browser, where nothing can be connected to. What would leave it ends here, before
// a name is even looked up, and whoever answers the request that wanted it can tell (Watch).

// ContextDialer makes connections.
type ContextDialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Any is a dialer for every address, as those of devices are, or in a browser for none.
func Any(d *net.Dialer) ContextDialer {
	if inBrowser {
		return nowhere{}
	}
	return d
}

type nowhere struct{}

func (nowhere) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	return nil, NoWay(ctx)
}

// noWay is an error of the kind errors.ErrUnsupported.
type noWay struct{}

func (noWay) Error() string {
	return "the demo runs in your browser and connects to nothing outside it"
}
func (noWay) Is(target error) bool { return target == errors.ErrUnsupported }

type watched struct{}

// NoWay is the error of what needs a network in the demo. It tells who watches ctx.
func NoWay(ctx context.Context) error {
	if wanted, ok := ctx.Value(watched{}).(*atomic.Bool); ok {
		wanted.Store(true)
	}
	return noWay{}
}

// Watch gives a context for a request, and whether something under it needed a network that is not there.
func Watch(ctx context.Context) (context.Context, func() bool) {
	wanted := new(atomic.Bool)
	return context.WithValue(ctx, watched{}, wanted), wanted.Load
}
