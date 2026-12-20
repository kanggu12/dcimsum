// Package udptest opens the UDP ports that the pretend devices of the tests answer on.
package udptest

import (
	"net"
	"testing"
)

// Listen opens a UDP port of this machine's own loopback until the test ends.
func Listen(t testing.TB) *net.UDPConn {
	t.Helper()
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pc.Close() })
	return pc
}
