package hw

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/bougou/go-ipmi/pkg/bmc"
	"github.com/bougou/go-ipmi/pkg/clock"
	"github.com/bougou/go-ipmi/pkg/hal/mock"
	"github.com/bougou/go-ipmi/pkg/server"
	"github.com/bougou/go-ipmi/pkg/transport/udp"
	"github.com/bougou/go-ipmi/pkg/types"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// pinned is the certificates of BMCs, of which one is trusted when known is set.
type pinned struct{ known bool }

func (p *pinned) Check(context.Context, string, int, *x509.Certificate) error { return nil }

func (p *pinned) Known(context.Context, string, int) (bool, error) { return p.known, nil }

// A BMC whose HTTPS port does not answer, and which takes only IPMI's suite without encryption: it
// is read that way when the device is set to IPMI, and not when IPMI is only what is tried next.
// With a certificate trusted there it is not asked over IPMI at all.
func TestNoWayDownToWeakIPMI(t *testing.T) {
	b := bmc.New(bmc.DeviceInfo{IPMIVersion: 0x20}, [16]byte{1}, mock.New(), bmc.WithClock(clock.Real), bmc.WithCipherSuites([]types.CipherSuiteID{1}))
	user, err := b.Users.Add(2, "admin")
	if err != nil {
		t.Fatal(err)
	}
	user.SetPassword([]byte("right"))
	user.Enabled = true
	user.ChannelAccess[1] = bmc.UserChannelAccess{MaxPrivilege: bmc.PrivilegeLevelAdministrator, Enabled: true}
	pc, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 2, 1), Port: 623})
	if errors.Is(err, os.ErrPermission) {
		t.Skip("the port of IPMI takes root, as in the container of scripts/throwaway.sh")
	}
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	srv := server.NewServer(b, udp.Wrap(pc))
	go func() { _ = srv.Serve(context.Background()) }()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	for _, tc := range []struct {
		protocol string
		known    bool
		// says is in the error; empty for a read that works.
		says string
	}{
		{"ipmi", true, ""},
		{"auto", false, "suite 1"},
		{"auto", true, "IPMI is not tried"},
	} {
		tg := collect.BMCTarget{Name: "bmc", Address: "127.0.2.1", Protocol: tc.protocol, TLS: "pin", Username: "admin", Password: "right", Pins: &pinned{tc.known}}
		_, res, err := NewReader(nil).Read(ctx, tg, collect.Status)
		if (err == nil) != (tc.says == "") || (err == nil && res == nil) || (err != nil && !strings.Contains(err.Error(), tc.says)) {
			t.Errorf("%s, known %v: read %v", tc.protocol, tc.known, err)
		}
		s, err := NewReader(nil).Open(ctx, tg, collect.Order{Action: "off"})
		if (err == nil) != (tc.says == "") || (err != nil && !strings.Contains(err.Error(), tc.says)) {
			t.Errorf("%s, known %v: an order %v", tc.protocol, tc.known, err)
		}
		if err == nil {
			s.Close(ctx)
		}
	}
}
