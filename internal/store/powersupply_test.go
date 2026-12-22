package store

import (
	"context"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
)

// psu is a row of bmc.psus, with what it takes in.
func psu(name, state string, input float64) map[string]any {
	return map[string]any{"name": name, "state": state, "input_watts": input}
}

// A server with a dead power supply runs on its other cord, and goes dark with it: the cable in the
// dead one is no second way.
func TestPowerChainDeadSupply(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	// both1 is on both PDUs, with its second supply dead; both2's fault is of one that still works.
	ran(t, s, f.both1, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_watts": 1000.0, "bmc.psus": []any{psu("Power Supply Bay 1", "ok", 1000), psu("Power Supply Bay 2", "critical", 0)}}})
	ran(t, s, f.both2, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_watts": 1000.0, "bmc.psus": []any{psu("PSU1", "ok", 480), psu("PSU2", "warning", 520)}}})
	out, err := s.PowerFailure(ctx, s.Read(), "source", f.srcA)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Dark) != 2 || out.Dark[0].Name != "both1" || out.Dark[0].Cords != 2 || out.Dark[0].Left != 0 || out.Dark[1].Name != "on-a" {
		t.Fatalf("dark when UPS-A fails: %+v", out.Dark)
	}
	if len(out.OneWay) != 1 || out.OneWay[0].Name != "both2" {
		t.Fatalf("on one way when UPS-A fails: %+v", out.OneWay)
	}
	// B fails: both1 loses nothing, and what it draws is all on A already.
	if out, err = s.PowerFailure(ctx, s.Read(), "source", f.srcB); err != nil {
		t.Fatal(err)
	}
	for _, d := range append(out.Dark, out.OneWay...) {
		if d.Name == "both1" {
			t.Fatalf("both1 when UPS-B fails: %+v", d)
		}
	}
	c, err := s.PowerChain(ctx, s.Read(), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	// A carries all of both1 and on-a and half of both2, B the other half and single-b; when B fails
	// only both2's half moves.
	a, b := nodeOf(c, "pdu", f.pduA), nodeOf(c, "pdu", f.pduB)
	if a.LoadW != 2100 || b.LoadW != 900 || *a.WorstW != 2600 {
		t.Fatalf("pdu-a %v, at worst %v, pdu-b %v", a.LoadW, *a.WorstW, b.LoadW)
	}
	if c.OneSource != 2 {
		t.Fatalf("%d not redundant", c.OneSource)
	}
	// Its fault names the part it hangs on and the supply that is out.
	if _, err := s.RecheckPower(ctx); err != nil {
		t.Fatal(err)
	}
	var subject, detail string
	var value float64
	if err := s.Read().QueryRowContext(ctx, "SELECT subject, detail, value FROM issues WHERE closed_at IS NULL AND device_id = ? AND code = ?", f.both1, health.PowerSingleSource).Scan(&subject, &detail, &value); err != nil {
		t.Fatal(err)
	}
	if subject != "pdu-a" || detail != "pdu Power Supply Bay 2" || value != 1 {
		t.Fatalf("the fault of both1: %q %q %v", subject, detail, value)
	}
	// Each PDU's own page takes it so too: all of both1 is on A, and none of it on B.
	if v, err := s.PDULoad(ctx, s.Read(), f.pduB); err != nil || v.LoadW != 900 || v.AloneW != 1400 || v.Outlets[0].SupplyOut != "Power Supply Bay 2" || v.Outlets[1].SupplyOut != "" {
		t.Fatalf("pdu-b: %+v %v", v, err)
	}
	if v, err := s.PDULoad(ctx, s.Read(), f.pduA); err != nil || v.LoadW != 2100 || v.AloneW != 2600 {
		t.Fatalf("pdu-a: %+v %v", v, err)
	}
	// The supply put right, the server is redundant again.
	ran(t, s, f.both1, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_watts": 1000.0, "bmc.psus": []any{psu("Power Supply Bay 1", "ok", 500), psu("Power Supply Bay 2", "ok", 500)}}})
	if out, err = s.PowerFailure(ctx, s.Read(), "source", f.srcA); err != nil || len(out.Dark) != 1 || len(out.OneWay) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
}

// What a dead supply does to its cable is said with it.
func TestDeadSupplyNamed(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	// This machine counts its supplies from 0, behind sockets marked 1 and 2.
	ran(t, s, f.both1, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.psus": []any{psu("PSU 0", "ok", 1000), psu("PSU 1", "critical", 0)}}})
	feeds, err := s.DeviceFeeds(ctx, s.Read(), f.both1)
	if err != nil || len(feeds.Cords) != 2 || feeds.Cords[0].SupplyOut != "" || feeds.Cords[1].SupplyOut != "PSU 1" || feeds.Shared == nil || feeds.Shared.Name != "pdu-a" {
		t.Fatalf("%+v %v", feeds, err)
	}
	out, err := s.PowerFailure(ctx, s.Read(), "source", f.srcA)
	if err != nil || len(out.Dark) != 2 || len(out.Dark[0].SuppliesOut) != 1 || out.Dark[0].SuppliesOut[0] != "PSU 1" || len(out.Dark[1].SuppliesOut) != 0 {
		t.Fatalf("%+v %v", out.Dark, err)
	}
	// A server that draws power with a fault on all of its supplies runs on one of them, which is not
	// known: its cables count as before.
	ran(t, s, f.both1, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_watts": 1000.0, "bmc.psus": []any{psu("PSU 0", "critical", 0), psu("PSU 1", "critical", 0)}}})
	if out, err = s.PowerFailure(ctx, s.Read(), "source", f.srcA); err != nil || len(out.Dark) != 1 || len(out.OneWay) != 2 {
		t.Fatalf("%+v %v", out, err)
	}
	if feeds, err := s.DeviceFeeds(ctx, s.Read(), f.both1); err != nil || feeds.Shared != nil {
		t.Errorf("its two ways are said to come through %+v, %v", feeds.Shared, err)
	}
	// So does the page of one whose two cables are in one PDU, as the list of issues does.
	ran(t, s, f.onA, "redfish", "ok", &Observation{Facts: map[string]any{"bmc.power_watts": 600.0, "bmc.psus": []any{psu("PSU 0", "critical", 0), psu("PSU 1", "critical", 0)}}})
	if feeds, err := s.DeviceFeeds(ctx, s.Read(), f.onA); err != nil || feeds.Shared == nil || feeds.Shared.Name != "pdu-a" {
		t.Errorf("%+v, %v", feeds, err)
	}
}

func TestSupplyKey(t *testing.T) {
	for name, want := range map[string]string{
		"PSU2": "2", "psu 2": "2", "PS-2": "2", "Power Supply 2": "2", "Power Supply Bay 2": "2", "PSU.Slot.2": "2", "PowerSupply02": "2", "2": "2",
		"PSU1 (1600 W)": "1", "전원 2": "2", "PSU A": "a", "ps b": "b", "Power": "", "eth0 1": "", "": "",
	} {
		if got := supplyKey(name); got != want {
			t.Errorf("%q is %q, not %q", name, got, want)
		}
	}
}
