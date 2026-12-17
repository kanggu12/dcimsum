package collect

import (
	"context"
	"fmt"
	"net"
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

// HostKeyTypes is what a HostKeys may also do: tell which key types are trusted for an address.
// The SSH side then asks the server for a key of those types only, so that a server that also
// offers a newer type, or a library that comes to prefer another, does not look like a changed
// key.
type HostKeyTypes interface {
	KnownTypes(ctx context.Context, address string, port int) ([]string, error)
}

// HostKeysVia is what a HostKeys may also do: check the hosts behind a chain of jump hosts on
// their own, so that the same private address behind two jump hosts is two machines with two
// keys. A HostKeys without it checks every address as if reached straight.
type HostKeysVia interface {
	Via(chain string) HostKeys
}

// KeysVia is keys for the hosts behind hops.
func KeysVia(keys HostKeys, hops []Hop) HostKeys {
	if v, ok := keys.(HostKeysVia); ok {
		return v.Via(Chain(hops))
	}
	return keys
}

// Chain names a chain of jump hosts as host:port>host:port, empty for none.
func Chain(hops []Hop) string {
	parts := make([]string, len(hops))
	for i, h := range hops {
		port := h.Port
		if port == 0 {
			port = 22
		}
		parts[i] = net.JoinHostPort(h.Address, strconv.Itoa(port))
	}
	return strings.Join(parts, ">")
}

// Tunneler is what an SSHCollector may also do: open TCP connections through hosts, for the BMC
// side to reach a BMC that only a jump host can reach. It shares the connections to the hosts
// with the collection runs.
type Tunneler interface {
	Dialer(hops []Hop, keys HostKeys) Dialer
}

// FailureForgetter is what an SSHCollector may also do: forget the failures it remembers to
// spare a host repeated attempts (a jump host that refused a credential), for when someone asks
// for a collection now, after fixing what was wrong.
type FailureForgetter interface {
	ForgetFailures()
}
