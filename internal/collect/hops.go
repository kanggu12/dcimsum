package collect

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// HopError is a failure on the way to a device: at one of the hosts of its access path, not at
// the device. Its Err is an *Error, so ClassOf gives the class through it; the manager reads Hop
// to know whose credential an auth failure was.
type HopError struct {
	// Hop is the index of the host in the path, from 0.
	Hop     int
	Address string
	Err     error
}

func (e *HopError) Error() string {
	return fmt.Sprintf("jump host %d (%s): %v", e.Hop+1, e.Address, e.Err)
}

func (e *HopError) Unwrap() error { return e.Err }

// OnTheWay is whether a failure was not the address's that was connected to: that of a jump host, of one that has no
// room for another connection, or of the gateway that the way begins at.
func OnTheWay(err error) bool {
	var hop *HopError
	if errors.As(err, &hop) {
		return true
	}
	switch ClassOf(err) {
	case Busy, GatewayOffline, GatewayRefused:
		return err != nil
	}
	return false
}

// HostKeyTypes is what a HostKeys may also do: tell which key types are trusted for an address.
// The SSH side then asks the server for a key of those types only, so that a server that also
// offers a newer type, or a library that comes to prefer another, does not look like a changed
// key.
type HostKeyTypes interface {
	KnownTypes(ctx context.Context, address string, port int) ([]string, error)
}

// Gateway is a program that runs in another network and connects to dcimsum from there: a way that begins at it begins
// in that network (internal/gateway).
type Gateway struct {
	ID   int64
	Name string
	// Dial opens TCP and UDP connections from where it stands. Its errors are those of a connection from here, and
	// *Error of the classes GatewayOffline and GatewayRefused.
	Dial Dialer
	// Lookup finds the addresses of a name as the gateway knows them.
	Lookup func(ctx context.Context, name string) ([]netip.Addr, error)
	// Watch notes how the gateway is now. What it gives tells later, of something that failed, whether the gateway was
	// lost meanwhile, so that the failure says nothing of the device. nil says that it never is.
	Watch func() func() bool
	// Reader makes readings where the gateway stands; nil where it makes none.
	Reader GatewayReader
}

// Noted is Watch, also of a way that begins here or at a gateway that cannot tell: that is never lost.
func (g *Gateway) Noted() (lost func() bool) {
	if g == nil || g.Watch == nil {
		return func() bool { return false }
	}
	return g.Watch()
}

// GatewayReader makes the readings that go back and forth hundreds of times at a gateway, and brings back what came of
// them: over a line of 100 ms such a reading takes minutes from here. The secret of the device goes with the request, and
// is kept there for that reading alone.
type GatewayReader interface {
	ReadSNMP(ctx context.Context, t SNMPTarget) (*Result, error)
	ReadIPMI(ctx context.Context, t BMCTarget, scope Scope) (*Result, error)
}

// Path is how a device is reached: from a gateway, or from here when that is nil, and from there through hosts.
type Path struct {
	Gateway *Gateway
	Hops    []Hop
}

// Straight is whether there is nothing on the way.
func (p Path) Straight() bool { return p.Gateway == nil && len(p.Hops) == 0 }

// Part is the path as far as its host i.
func (p Path) Part(i int) Path { return Path{Gateway: p.Gateway, Hops: p.Hops[:i]} }

// HostKeysVia is what a HostKeys may also do: check the hosts behind a path on their own, so that
// the same private address behind two jump hosts, or two gateways, is two machines with two
// keys. A HostKeys without it checks every address as if reached straight.
type HostKeysVia interface {
	Via(chain string) HostKeys
}

// KeysVia is keys for the hosts that a path leads to.
func KeysVia(keys HostKeys, p Path) HostKeys {
	if v, ok := keys.(HostKeysVia); ok {
		return v.Via(Chain(p))
	}
	return keys
}

// Chain names what is on a path as gateway:3>host:port>host:port, empty for nothing. The gateway is there by its id: it
// may be called something else tomorrow, and be the same.
func Chain(p Path) string {
	var parts []string
	if p.Gateway != nil {
		parts = append(parts, "gateway:"+strconv.FormatInt(p.Gateway.ID, 10))
	}
	for _, h := range p.Hops {
		port := h.Port
		if port == 0 {
			port = 22
		}
		parts = append(parts, net.JoinHostPort(h.Address, strconv.Itoa(port)))
	}
	return strings.Join(parts, ">")
}

// Tunneler is what an SSHCollector may also do: open TCP connections through hosts, for the BMC
// side to reach a BMC that only a jump host can reach. It shares the connections to the hosts
// with the collection runs.
type Tunneler interface {
	Dialer(p Path, keys HostKeys) Dialer
}

// FailureForgetter is what an SSHCollector may also do: forget the failures it remembers to
// spare a host repeated attempts (a jump host that refused a credential), for when someone asks
// for a collection now, after fixing what was wrong.
type FailureForgetter interface {
	ForgetFailures()
}
