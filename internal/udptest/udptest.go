// Package udptest opens the UDP ports that the pretend devices of the tests answer on.
package udptest

import (
	"net"
	"runtime"
	"strings"
	"testing"
)

// Listen opens a UDP port of this machine's own loopback until the test ends.
func Listen(t testing.TB) *net.UDPConn {
	t.Helper()
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	Opened(t, err)
	t.Cleanup(func() { pc.Close() })
	return pc
}

// Opened ends the test when a UDP port did not open: as failed, and under Wine as skipped. Go sets
// SIO_UDP_CONNRESET on every UDP socket on Windows and Wine refuses it, so that no UDP socket opens
// there at all. A Windows machine runs these tests.
func Opened(t testing.TB, err error) {
	t.Helper()
	if err == nil {
		return
	}
	if runtime.GOOS == "windows" && strings.Contains(err.Error(), "wsaioctl") {
		t.Skip("this Windows (Wine) opens no UDP sockets")
	}
	t.Fatal(err)
}
