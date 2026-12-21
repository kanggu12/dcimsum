package hw

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/kvm"
)

// The KVM's websocket goes to the BMC's HTTPS port, or to another one only where its certificate
// was trusted already: a certificate is trusted at first sight, and the account goes with the
// request, so a port nobody trusted before is not dialed at all.
func TestWebSocketPort(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var dialed []string
	base := collect.BMCTarget{Name: "gpu01", Address: "192.0.2.10", Protocol: "redfish", Username: "admin", Password: "pw", TLS: "pin",
		// Nothing is reached: what was dialed is what counts.
		Dial: func(_ context.Context, _, address string) (net.Conn, error) {
			mu.Lock()
			dialed = append(dialed, address)
			mu.Unlock()
			return nil, errors.New("no route to host")
		}}
	r := NewReader(nil)
	for _, c := range []struct {
		port   int
		known  bool
		class  string
		dialed string
	}{
		{0, false, collect.Unreachable, "192.0.2.10:443"},
		{443, false, collect.Unreachable, "192.0.2.10:443"},
		{8443, false, collect.NotConfigured, ""},
		{8443, true, collect.Unreachable, "192.0.2.10:8443"},
	} {
		mu.Lock()
		dialed = nil
		mu.Unlock()
		tg := base
		tg.Pins = &pinned{known: c.known}
		_, err := r.Graphical(ctx, tg, collect.KVMWay{Kind: kvm.WebSocket, Port: c.port})
		mu.Lock()
		got := slices.Clone(dialed)
		mu.Unlock()
		if collect.ClassOf(err) != c.class || (c.dialed == "") != (len(got) == 0) || c.dialed != "" && !slices.Contains(got, c.dialed) {
			t.Errorf("port %d, trusted %v: %v, dialed %v", c.port, c.known, err, got)
		}
		if c.class == collect.NotConfigured && !strings.Contains(err.Error(), "HTTPS port 443") {
			t.Errorf("port %d: %v", c.port, err)
		}
	}
}
