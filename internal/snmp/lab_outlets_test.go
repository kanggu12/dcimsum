//go:build lab

package snmp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// TestLabOutlets switches outlets of the lab's PDU over both versions, with the accounts that may
// write and with those that only read, and leaves them as they were.
func TestLabOutlets(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	at := func(c collect.SNMPTarget) collect.SNMPTarget {
		c.Address, c.Port, c.Kind, c.Scope = "pdu1", 161, "pdu", collect.Status
		return c
	}
	reader := at(collect.SNMPTarget{Community: labCommunity})
	writer := labUser
	writer.Name, writer.AuthPassword, writer.PrivPassword = "labswitcher", "Lab-Snmp-Sign2", "Lab-Snmp-Encrypt2"
	for version, write := range map[string]collect.SNMPTarget{"v2c": at(collect.SNMPTarget{Community: "lab-write-community"}), "v3": at(collect.SNMPTarget{User: &writer})} {
		got, err := SwitchOutlets(ctx, write, reader, []string{"5"}, OutletOff, DefaultOutletTimes)
		if err != nil || got[0].Err != nil || got[0].Before != OutletOn || got[0].After != OutletOff {
			t.Fatalf("%s off: %+v %v", version, got, err)
		}
		got, err = SwitchOutlets(ctx, write, reader, []string{"5"}, OutletOn, DefaultOutletTimes)
		if err != nil || got[0].Err != nil || got[0].After != OutletOn {
			t.Fatalf("%s on: %+v %v", version, got, err)
		}
	}
	// A cycle is off for the five seconds of the PDU, and on again.
	start := time.Now()
	write := at(collect.SNMPTarget{Community: "lab-write-community"})
	got, err := SwitchOutlets(ctx, write, reader, []string{"Outlet 6"}, OutletCycle, DefaultOutletTimes)
	if err != nil || got[0].Err != nil || got[0].After != OutletOn || time.Since(start) < 5*time.Second {
		t.Errorf("cycle: %+v %v after %s", got, err, time.Since(start))
	}
	// The read accounts get noAccess, and a community the PDU does not have no answer.
	for _, r := range []collect.SNMPTarget{reader, at(collect.SNMPTarget{User: &labUser})} {
		if got, err := SwitchOutlets(ctx, r, reader, []string{"5"}, OutletOff, DefaultOutletTimes); err != nil || got[0].Err == nil || got[0].Err.Class != collect.Permission {
			t.Errorf("a read account: %+v %v", got, err)
		}
	}
	wrong := at(collect.SNMPTarget{Community: "lab-guessed"})
	if _, err := SwitchOutlets(ctx, wrong, reader, []string{"5"}, OutletOff, DefaultOutletTimes); collect.ClassOf(err) != collect.AuthFailed || !strings.Contains(err.Error(), "for reading") {
		t.Errorf("a wrong community: %v", err)
	}
	// And the reading says so: outlet 5 is on.
	res, err := read(t, reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range res.Facts["pdu.outlets"].([]any) {
		if m := o.(map[string]any); m["outlet"] == "5" && m["state"] != "on" {
			t.Errorf("outlet 5 reads %v", m["state"])
		}
	}
}
