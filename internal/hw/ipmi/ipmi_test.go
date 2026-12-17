package ipmi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// snapshot is what go-ipmi read from the lab's ipmi_sim BMC (see TestLabRecordFixtures in
// internal/hw), with the container's network settings replaced by made-up ones.
func snapshot(t *testing.T) *Snapshot {
	t.Helper()
	data, err := os.ReadFile("testdata/ipmi1.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Snapshot *Snapshot `json:"snapshot"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Snapshot
}

// rows is a table fact's rows.
func rows(res *collect.Result, key string) []map[string]any {
	r, _ := res.Facts[key].([]map[string]any)
	return r
}

func TestStatusFromSnapshot(t *testing.T) {
	res := snapshot(t).Result(collect.Status)
	if err := bmc.Check(res); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"bmc.power_state": "on",
		// FAN2 runs below its lower non-critical line in the lab: the worst sensor is a
		// warning.
		"bmc.health": "warning",
		// No DCMI on ipmi_sim: the one power sensor, "Pwr Consumption", 70 raw times 4.
		"bmc.power_watts":  280.0,
		"bmc.inlet_temp_c": 24.0,
	}
	for k, v := range want {
		if res.Facts[k] != v {
			t.Errorf("%s = %#v, want %#v", k, res.Facts[k], v)
		}
	}
	for k := range res.Facts {
		if !bmc.Owns(collect.Status, k) {
			t.Errorf("a status read reported %s", k)
		}
	}
	if res.Addresses != nil {
		t.Error("a status read reported addresses")
	}
	sensors := rows(res, "bmc.sensors")
	if len(sensors) != 8 {
		t.Fatalf("%d sensors, want 8", len(sensors))
	}
	byName := map[string]map[string]any{}
	for _, s := range sensors {
		byName[s["name"].(string)] = s
	}
	cases := map[string]map[string]any{
		"Inlet Temp":      {"kind": "temperature", "unit": "celsius", "value": 24.0, "status": "ok", "upper_critical": 42.0, "upper_warning": 38.0, "lower_critical": 3.0, "lower_warning": 5.0},
		"FAN2":            {"kind": "fan", "unit": "rpm", "value": 1200.0, "status": "warning", "lower_warning": 1500.0, "lower_critical": 1000.0, "upper_warning": nil},
		"Pwr Consumption": {"kind": "power", "unit": "watts", "value": 280.0, "status": "ok", "upper_critical": 900.0, "upper_warning": 800.0},
		"12V":             {"kind": "voltage", "unit": "volts", "value": 12.0, "lower_critical": 10.8, "upper_critical": 13.2},
		"PS1 Curr Out":    {"kind": "current", "unit": "amps", "value": 2.3, "upper_critical": 25.0},
	}
	for name, cols := range cases {
		s := byName[name]
		if s == nil {
			t.Errorf("no sensor %s", name)
			continue
		}
		for c, v := range cols {
			if s[c] != v {
				t.Errorf("%s %s = %#v, want %#v", name, c, s[c], v)
			}
		}
	}
}

func TestFullFromSnapshot(t *testing.T) {
	res := snapshot(t).Result(collect.Full)
	if err := bmc.Check(res); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		// From the FRU written by lab/bmc/ipmi/fru.py.
		"bmc.system.manufacturer": "Lab Systems", "bmc.system.model": "LS-1U-2", "bmc.system.serial": "LSX24000117",
		"bmc.system.sku": "LS1U2-A", "bmc.system.asset_tag": "LAB-0117",
		"bmc.board.serial": "LSB24000117", "bmc.chassis.serial": "LSC24000117",
		// From Get Device ID: firmware 2.81, IPMI 2.0.
		"bmc.firmware": "2.81", "bmc.ipmi_version": "2.0",
		// The suite the lab BMC took after refusing 17.
		"bmc.ipmi_cipher_suite": int64(3),
		"bmc.ip":                "10.0.0.17", "bmc.mac": "02:00:00:00:01:17",
	}
	for k, v := range want {
		if res.Facts[k] != v {
			t.Errorf("%s = %#v, want %#v", k, res.Facts[k], v)
		}
	}
	if len(res.Addresses) != 1 || res.Addresses[0].Address != "10.0.0.17/24" || res.Addresses[0].MAC != "02:00:00:00:01:17" {
		t.Errorf("addresses %v", res.Addresses)
	}
	// The manufacturer id of ipmi_sim's example (4753) is not a known server maker.
	if res.Missing["bmc.vendor"] != "unsupported" {
		t.Errorf("vendor %v", res.Facts["bmc.vendor"])
	}
	sel := rows(res, "bmc.sel")
	if len(sel) != 7 {
		t.Fatalf("%d events, want 7", len(sel))
	}
	// Newest first, with the sensor named from the SDRs where it has one.
	first := sel[0]
	if first["id"] != "7" || first["time"] != "2026-12-12T21:05:51Z" || first["sensor"] != "12V" ||
		first["severity"] != "critical" || first["message"] != "Lower Critical - going low" {
		t.Errorf("newest event %v", first)
	}
	// A sensor the SDRs do not list is named by its type and number.
	if sel[1]["sensor"] != "Power Supply #0x0b" || sel[1]["message"] != "Power Supply Failure detected" {
		t.Errorf("second event %v", sel[1])
	}
	last := sel[6]
	if last["id"] != "1" || last["time"] != "2026-12-01T08:00:00Z" {
		t.Errorf("oldest event %v", last)
	}
	// The deassertion of the inlet warning says the condition cleared.
	found := false
	for _, e := range sel {
		if e["sensor"] == "Inlet Temp" && e["message"] == "Upper Non-critical - going high (deasserted)" {
			found = true
		}
	}
	if !found {
		t.Errorf("no deasserted inlet event in %v", sel)
	}
}

func TestPreInitTime(t *testing.T) {
	// A time stamp from before the BMC's clock was set counts seconds from its start.
	if !when(time.Unix(3600, 0)).IsZero() {
		t.Error("a time an hour after the BMC's start was taken for 1970")
	}
	if got := when(time.Unix(1765000000, 0)); got.IsZero() || got.Location() != time.UTC {
		t.Errorf("a real time became %v", got)
	}
}

func TestThresholdStatus(t *testing.T) {
	for in, want := range map[string]string{"ok": bmc.OK, "lnc": bmc.Warning, "unc": bmc.Warning, "lcr": bmc.Critical, "ucr": bmc.Critical, "lnr": bmc.Critical, "unr": bmc.Critical, "": bmc.Unknown} {
		if got := thresholdStatus(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestConnectError(t *testing.T) {
	// go-ipmi's messages as the lab's BMCs made it give them, the containers' addresses
	// replaced by made-up ones.
	cases := []struct {
		msg   string
		next  int
		class string
	}{
		{"connect20 failed after try all cipher suite ids ([17]), errs: \ncmd: RMCP+ Open Session failed with cipher suite id (17), err: client exchange failed, err: unpack session setup response failed, err: unpacked data is too short (2/8)", nextSuite, ""},
		{"connect20 failed after try all cipher suite ids ([3]), errs: \ncmd: rakp1 failed with cipher suite id (3), err: validate rakp2 message failed, err: RAKP2 authentication code mismatch: RAKP authentication failed", stop, collect.AuthFailed},
		{"connect20 failed after try all cipher suite ids ([3]), errs: \ncmd: rakp1 failed with cipher suite id (3), err: validate rakp2 message failed, err: RMCP+ status 0x0d: Unauthorized name", stop, collect.AuthFailed},
		{"cmd: Get Channel Authentication Capabilities failed, err: IPMI LAN: UDP exchange error after 3 attempt(s): read from conn failed: read udp 10.0.0.6:37637->10.0.0.5:623: read: connection refused", stop, collect.Unreachable},
		{"cmd: Get Channel Authentication Capabilities failed, err: IPMI LAN: UDP exchange error after 3 attempt(s): udp dial failed: lookup nothing-here.invalid on 10.0.0.53:53: no such host", stop, collect.Unreachable},
	}
	for _, c := range cases {
		next, e := connectError(context.Background(), errors.New(c.msg), "bmc", 623)
		if next != c.next || (c.class != "" && (e == nil || e.Class != c.class)) {
			t.Errorf("%q: next %d error %v", c.msg, next, e)
		}
		if e != nil && len(e.Error()) > 0 && e.Err != nil && containsNewline(e.Err.Error()) {
			t.Errorf("the detail spans lines: %q", e.Err.Error())
		}
	}
}

func containsNewline(s string) bool {
	for _, r := range s {
		if r == '\n' {
			return true
		}
	}
	return false
}

func TestThroughJumpHost(t *testing.T) {
	tg := collect.BMCTarget{Name: "bmc", Address: "10.0.0.5", Protocol: "ipmi", Username: "u", Password: "p",
		Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("not dialled") }}
	_, err := New(nil).Read(context.Background(), tg, collect.Status)
	if collect.ClassOf(err) != collect.Unsupported || !errors.Is(err, ErrNoJumpHost) {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
}

func TestBadTargets(t *testing.T) {
	for name, tg := range map[string]collect.BMCTarget{
		"no address":    {Address: "", Username: "u"},
		"bad port":      {Address: "bmc:70000", Username: "u"},
		"no credential": {Address: "10.0.0.5"},
	} {
		_, err := New(nil).Read(context.Background(), tg, collect.Status)
		if collect.ClassOf(err) != collect.NotConfigured {
			t.Errorf("%s: class %s (%v)", name, collect.ClassOf(err), err)
		}
	}
}
