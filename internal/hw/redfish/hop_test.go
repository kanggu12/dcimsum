package redfish

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// A jump host on the way to a BMC refuses its credential. The failure still says which host it
// was, so that the jump host's credential is counted and the page does not blame the BMC's.
func TestHopErrorKept(t *testing.T) {
	hopErr := &collect.HopError{Hop: 0, Address: "jump.example", Err: collect.Errorf(collect.AuthFailed, "the device refused the credential")}
	tg := collect.BMCTarget{Name: "b", Address: "192.0.2.10", Protocol: "redfish", TLS: "pin", Username: "admin", Password: "pw", Pins: newPins(),
		Dial: func(context.Context, string, string) (net.Conn, error) { return nil, hopErr }}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, err := New(nil).Read(ctx, tg, collect.Status)
	var he *collect.HopError
	if collect.ClassOf(err) != collect.AuthFailed || !errors.As(err, &he) || he.Address != "jump.example" {
		t.Fatalf("class %s, jump host kept %v: %v", collect.ClassOf(err), errors.As(err, &he), err)
	}
}
