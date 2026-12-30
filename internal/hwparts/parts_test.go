package hwparts

import (
	"encoding/json"
	"testing"
)

func facts(t *testing.T, all map[string]any) map[string]json.RawMessage {
	t.Helper()
	out := map[string]json.RawMessage{}
	for k, v := range all {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		out[k] = b
	}
	return out
}

type m = map[string]any

func TestOf(t *testing.T) {
	got := Of(facts(t, m{
		"bmc.psus": []m{
			{"name": "PSU 1", "state": "ok", "model": "PWR-1100", "serial": "P001"},
			{"name": "PSU 2", "state": "critical", "model": "PWR-1100", "serial": "P002"},
			{"name": "PSU 3", "state": "absent", "model": "", "serial": ""},
		},
		"storage.disks": []m{
			{"name": "sda", "vendor": "ATA", "model": "MZ7L31T9", "serial": "S6ABNX0T123456", "revision": "JXTC104Q", "size_bytes": 1920383410176.0, "rotational": false, "transport": "sata"},
			{"name": "sdb", "vendor": "DELL", "model": "PERC H755 Front", "serial": "00a1b2", "size_bytes": 7, "transport": "sas"},
			{"name": "sdc", "vendor": "DELL", "model": "LUN", "serial": "x1", "transport": "iscsi"},
			{"name": "sdd", "vendor": "", "model": "Array", "serial": "y", "transport": "sas"},
		},
		"storage.raid_arrays": []m{{"name": "c0/v0", "device": "/dev/sdd"}},
		"storage.smart":       []m{{"name": "sda", "health": "ok"}},
		"bmc.drives": []m{
			{"name": "Bay 3", "model": "MZ7L31T9HBLT", "serial": "S6ABNX0T123456", "capacity_bytes": 1920383410176.0, "media": "ssd", "health": "critical"},
			{"name": "Bay 4", "model": "ST4000NM", "serial": "ZC1", "capacity_bytes": 4000, "media": "hdd", "health": "ok"},
		},
		"memory.dimms": []m{
			{"slot": "A1", "size_bytes": 34359738368.0, "manufacturer": "Hynix", "part_number": "HMCG88 ", "serial": "80AD012345678901"},
			{"slot": "A2", "size_bytes": 0, "serial": "Not Specified"},
		},
		"bmc.dimms":        []m{{"name": "DIMM.Socket.A1", "size_bytes": 34359738368.0, "manufacturer": "Hynix", "serial": "45678901", "health": "ok", "state": "enabled"}},
		"gpu.devices":      []m{{"index": 0, "name": "NVIDIA A100-SXM4-80GB", "serial": "1562221012345", "vbios_version": "92.00.45"}},
		"baseboard.serial": "To Be Filled By O.E.M.",
		"snmp.parts":       "no table",
	}))
	want := []Part{
		{Kind: Power, Slot: "PSU 2", Model: "PWR-1100", Serial: "P002", Bad: true, Says: "critical"},
		{Kind: Disk, Slot: "sda (Bay 3)", Model: "MZ7L31T9", Serial: "S6ABNX0T123456", Firmware: "JXTC104Q", SizeBytes: 1920383410176, Media: "ssd", Bad: true, Says: "critical"},
		{Kind: Power, Slot: "PSU 1", Model: "PWR-1100", Serial: "P001"},
		{Kind: Disk, Slot: "Bay 4", Model: "ST4000NM", Serial: "ZC1", SizeBytes: 4000, Media: "hdd"},
		{Kind: Memory, Slot: "A1", Manufacturer: "Hynix", PartNumber: "HMCG88", Serial: "80AD012345678901", SizeBytes: 34359738368},
		{Kind: GPU, Slot: "GPU 0", Manufacturer: "NVIDIA", Model: "A100-SXM4-80GB", Serial: "1562221012345", Firmware: "92.00.45"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d parts, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("part %d\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
	if n := len(Of(nil)); n != 0 {
		t.Errorf("%d parts of nothing", n)
	}
}

// The members of a stack are parts; the one chassis of a switch is the switch.
func TestOfASwitch(t *testing.T) {
	rows := []m{{"name": "Chassis", "class": "chassis", "model": "S48", "serial": "A"}, {"name": "PSU 0", "class": "power_supply", "model": "P", "serial": "B"}, {"name": "Slot 1", "class": "module", "model": "M", "serial": ""}}
	if got := Of(facts(t, m{"snmp.parts": rows})); len(got) != 2 || got[0].Kind != Power || got[1].Kind != Module {
		t.Errorf("%+v", got)
	}
	rows = append(rows, m{"name": "Member 2", "class": "chassis", "model": "S48", "serial": "C"})
	if got := Of(facts(t, m{"snmp.parts": rows})); len(got) != 4 {
		t.Errorf("%+v", got)
	}
}

func TestSame(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"S6ABNX0T123456", "s6abnx0t123456 ", true},
		{"0000A1B2C3D4", "A1B2C3D4", true},
		{"80AD012345678901", "45678901", true},
		{"P001", "P002", false},
		{"", "", false},
		{"1", "X1", false},
	} {
		if got := Same(c.a, c.b); got != c.want {
			t.Errorf("%q and %q: %v", c.a, c.b, got)
		}
	}
}
