package redfish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// read reads a fixture and fails the test on an error or a result that breaks the catalog.
func read(t *testing.T, tg collect.BMCTarget, scope collect.Scope) *collect.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := New(nil).Read(ctx, tg, scope)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := bmc.Check(res); err != nil {
		t.Fatalf("the result breaks the catalog: %v", err)
	}
	return res
}

// readErr reads a target that must fail.
func readErr(t *testing.T, tg collect.BMCTarget) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := New(nil).Read(ctx, tg, collect.Status)
	if err == nil {
		t.Fatalf("read worked, want a failure: %v", res.Facts)
	}
	return err
}

// table is a table fact's rows.
func table(res *collect.Result, key string) []map[string]any {
	rows, _ := res.Facts[key].([]map[string]any)
	return rows
}

// find is the row of a table whose column has a value.
func find(rows []map[string]any, col string, v any) map[string]any {
	for _, r := range rows {
		if r[col] == v {
			return r
		}
	}
	return nil
}

func TestReadMockups(t *testing.T) {
	cases := []struct {
		file string
		// Facts both scopes report, then those only a full read reports, as the DMTF
		// mockup files give them.
		state, full map[string]any
		sensors     int
		events      []string
		psus        int
		missing     []string
	}{
		{
			file: "rackmount1.json",
			// The system's rolled-up health is Warning: CPU1 is above its caution line.
			state: map[string]any{"bmc.power_state": "on", "bmc.health": "warning", "bmc.power_watts": 374.0, "bmc.inlet_temp_c": 24.8},
			full: map[string]any{
				"bmc.system.manufacturer": "Contoso", "bmc.system.model": "3500", "bmc.system.serial": "437XR1138R2",
				"bmc.system.uuid": "38947555-7742-3448-3784-823347823834", "bmc.system.sku": "8675309",
				"bmc.bios.version": "P79 v1.45 (12/06/2017)", "bmc.cpu_count": int64(2), "bmc.cpu_cores": int64(8),
				"bmc.memory_total_bytes": int64(96 << 30), "bmc.firmware": "1.45.455b66-rev4", "bmc.model": "Joo Janta 200",
				"bmc.mac": "23:11:8a:33:cf:ea", "bmc.ip": "192.168.0.10", "bmc.chassis.serial": "437XR1138R2", "bmc.redfish_version": "1.15.0",
			},
			// 41 sensors, of which the 11 of the empty second power supply bay are absent.
			sensors: 30, events: []string{"2", "1"}, psus: 2,
			missing: []string{"bmc.board.serial", "bmc.vendor", "bmc.ipmi_version"},
		},
		{
			file:  "liquid-cooled.json",
			state: map[string]any{"bmc.power_state": "on", "bmc.health": "ok", "bmc.power_watts": 374.0, "bmc.inlet_temp_c": 24.8},
			full: map[string]any{
				"bmc.system.serial": "437XR1138R2", "bmc.firmware": "1.45.455b66-rev4", "bmc.ip": "192.168.0.10",
			},
			sensors: 30, events: []string{"1"}, psus: 2,
		},
		{
			// Only the older Thermal and Power: no Sensors collection, no subsystems.
			file:  "catfish.json",
			state: map[string]any{"bmc.power_state": "on", "bmc.health": "ok", "bmc.power_watts": 224.0, "bmc.inlet_temp_c": 25.0},
			full: map[string]any{
				"bmc.system.manufacturer": "CatfishManufacturer", "bmc.system.model": "YellowCat1000", "bmc.system.serial": "2M220100SL",
				"bmc.system.asset_tag": "CATFISHASSETTAG", "bmc.bios.version": "X00.1.2.3.4(build-23)", "bmc.firmware": "1.00",
				"bmc.model": "CatfishBMC", "bmc.mac": "aa:bb:cc:dd:ee:ff", "bmc.ip": "192.168.0.10",
			},
			// Four temperatures, two fans and the power draw.
			sensors: 7, events: []string{"2", "1"}, psus: 0,
			// An all-zero UUID is no UUID; no processor summary or processors.
			missing: []string{"bmc.system.uuid", "bmc.cpu_model", "bmc.cpu_count", "bmc.psus"},
		},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			f := newFixture(t, c.file)
			res := read(t, f.target(), collect.Status)
			for k, v := range c.state {
				if res.Facts[k] != v {
					t.Errorf("status %s = %#v, want %#v", k, res.Facts[k], v)
				}
			}
			for k := range res.Facts {
				if !bmc.Owns(collect.Status, k) {
					t.Errorf("a status read reported %s", k)
				}
			}
			if res.Addresses != nil {
				t.Errorf("a status read reported addresses: they would replace the full read's")
			}
			if n := len(table(res, "bmc.sensors")); n != c.sensors {
				t.Errorf("%d sensors, want %d", n, c.sensors)
			}
			if res.Partial {
				t.Errorf("partial: %v", res.Missing)
			}
			// It gives the event log's newest entries, and the same as the full read does.
			var recent []string
			for _, e := range res.Events {
				recent = append(recent, e.ID)
			}
			if strings.Join(recent, ",") != strings.Join(c.events, ",") {
				t.Errorf("newest entries %v, want %v", recent, c.events)
			}
			// It asks for nothing that only the inventory needs.
			for _, p := range []string{"/Memory", "/Processors", "/Storage", "/EthernetInterfaces"} {
				if f.askedFor(p) {
					t.Errorf("a status read asked for %s", p)
				}
			}

			res = read(t, f.target(), collect.Full)
			for k, v := range c.state {
				if res.Facts[k] != v {
					t.Errorf("full %s = %#v, want %#v", k, res.Facts[k], v)
				}
			}
			for k, v := range c.full {
				if res.Facts[k] != v {
					t.Errorf("full %s = %#v, want %#v", k, res.Facts[k], v)
				}
			}
			var ids []string
			for _, e := range table(res, "bmc.sel") {
				ids = append(ids, e["id"].(string))
			}
			if strings.Join(ids, ",") != strings.Join(c.events, ",") {
				t.Errorf("events %v, want %v (newest first, the looping next link read once)", ids, c.events)
			}
			if n := len(table(res, "bmc.psus")); n != c.psus {
				t.Errorf("%d power supplies, want %d", n, c.psus)
			}
			for _, k := range c.missing {
				if _, ok := res.Missing[k]; !ok {
					t.Errorf("%s not noted as missing (%v)", k, res.Facts[k])
				}
			}
			if len(res.Addresses) == 0 || res.Addresses[0].Interface != "bmc" {
				t.Errorf("addresses %v", res.Addresses)
			}
			if res.Partial {
				t.Errorf("partial: %v", res.Missing)
			}
			if len(res.Raw) == 0 || !json.Valid(res.Raw) {
				t.Errorf("raw output missing or not JSON")
			}
			f.done()
		})
	}
}

func TestReadDetails(t *testing.T) {
	f := newFixture(t, "rackmount1.json")
	res := read(t, f.target(), collect.Full)
	// The sensors keep the BMC's thresholds and status.
	cpu := find(table(res, "bmc.sensors"), "name", "CPU #1 Temperature")
	if cpu == nil || cpu["kind"] != "temperature" || cpu["unit"] != "celsius" || cpu["status"] != "warning" ||
		cpu["upper_warning"] != 42.0 || cpu["upper_critical"] != 45.0 || cpu["lower_critical"] != nil {
		t.Errorf("CPU sensor %v", cpu)
	}
	fan := find(table(res, "bmc.sensors"), "name", "CPU #1 Fan Speed")
	if fan == nil || fan["kind"] != "fan" || fan["unit"] != "percent" || fan["lower_warning"] != 5.0 {
		t.Errorf("fan %v", fan)
	}
	// The empty bay is absent, the other one warns (a predicted failure).
	if p := find(table(res, "bmc.psus"), "name", "Power Supply Bay 2"); p == nil || p["state"] != "absent" {
		t.Errorf("bay 2 %v", p)
	}
	if p := find(table(res, "bmc.psus"), "name", "Power Supply Bay 1"); p == nil || p["state"] != "warning" || p["input_watts"] != 937.4 || p["capacity_watts"] != 400.0 {
		t.Errorf("bay 1 %v", p)
	}
	// A VLAN interface repeats its port's MAC and is not a second row.
	if n := len(table(res, "bmc.nics")); n != 3 {
		t.Errorf("%d network ports, want 3", n)
	}
	// The BMC's address with its prefix; the host interface (ToHost) is not it.
	if len(res.Addresses) != 1 || res.Addresses[0].Address != "192.168.0.10/22" || res.Addresses[0].MAC != "23:11:8a:33:cf:ea" {
		t.Errorf("addresses %v", res.Addresses)
	}
	if e := table(res, "bmc.sel")[0]; e["time"] != "2012-03-07T14:45:00Z" || e["severity"] != "critical" || e["sensor"] != "Temperature #2" {
		t.Errorf("newest event %v", e)
	}
	f.done()

	// The liquid-cooled mockup sends a registry message with its arguments beside it.
	f = newFixture(t, "liquid-cooled.json")
	res = read(t, f.target(), collect.Full)
	want := "Temperature 'CPU#1 Coolant' reading of 47 degrees (C) is above the 45 upper caution threshold."
	if e := table(res, "bmc.sel")[0]; e["message"] != want || e["severity"] != "warning" {
		t.Errorf("event %v", e)
	}
	f.done()
}

func TestPinTrustedThenChanged(t *testing.T) {
	a := newFixture(t, "catfish.json")
	b := newFixtureOwnCert(t, "catfish.json")
	p := newPins()
	// One address, dialled to a or b: as when a BMC's board is swapped, or someone sits in
	// between.
	tg := collect.BMCTarget{Name: "bmc", Address: "bmc.example.test", Protocol: "redfish", TLS: "pin", Username: fxUser, Password: fxPass, Pins: p}
	var to atomic.Value
	to.Store(a.addr())
	tg.Dial = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, to.Load().(string))
	}
	read(t, tg, collect.Status)
	read(t, tg, collect.Status)
	if p.count() != 2 {
		// One check per read, not one per connection.
		t.Errorf("%d pin checks for two reads", p.checks)
	}
	to.Store(b.addr())
	err := readErr(t, tg)
	if collect.ClassOf(err) != collect.TLSPinChanged || errors.Is(err, ErrNoService) {
		t.Fatalf("class %s (%v), want %s and not a missing service", collect.ClassOf(err), err, collect.TLSPinChanged)
	}
	if logins, _ := b.counts(); logins != 0 {
		t.Errorf("the password went to a BMC whose certificate changed")
	}
	a.done()
	b.done()
}

func TestWrongPassword(t *testing.T) {
	f := newFixture(t, "catfish.json")
	tg := f.target()
	tg.Password = "not-the-password"
	err := readErr(t, tg)
	if collect.ClassOf(err) != collect.AuthFailed || errors.Is(err, ErrNoService) {
		t.Fatalf("class %s (%v)", collect.ClassOf(err), err)
	}
	if logins, _ := f.counts(); logins != 1 {
		// Each failed login counts toward the BMC's lockout.
		t.Errorf("%d login attempts, want 1", f.logins)
	}
	f.done()
}

func TestSessionLimit(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.loginStatus = http.StatusServiceUnavailable
	err := readErr(t, f.target())
	if collect.ClassOf(err) != collect.Protocol || !strings.Contains(err.Error(), "no free Redfish session") {
		t.Fatalf("class %s (%v)", collect.ClassOf(err), err)
	}
	f.done()
}

func TestBasicAuthWithoutSessionService(t *testing.T) {
	f := newFixture(t, "catfish.json")
	f.loginStatus = http.StatusMethodNotAllowed
	res := read(t, f.target(), collect.Status)
	if res.Facts["bmc.power_state"] != "on" {
		t.Errorf("power state %v", res.Facts["bmc.power_state"])
	}
	if _, basic := f.counts(); basic == 0 {
		t.Error("no request carried basic auth")
	}
	f.done()
}

func TestLogoutAfterFailure(t *testing.T) {
	// The session expires on the BMC in the middle of the read.
	f := newFixture(t, "catfish.json")
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/redfish/v1/Chassis/1/Thermal") {
			answer(w, http.StatusUnauthorized, `{}`)
			return true
		}
		return false
	}
	err := readErr(t, f.target())
	if collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
	f.done()

	// The read is stopped (the server shuts down) in the middle of the read.
	f = newFixture(t, "catfish.json")
	ctx, cancel := context.WithCancel(context.Background())
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasPrefix(r.URL.Path, "/redfish/v1/Chassis/1/Thermal") {
			cancel()
			answer(w, http.StatusServiceUnavailable, `{}`)
			return true
		}
		return false
	}
	_, err = New(nil).Read(ctx, f.target(), collect.Full)
	if err == nil {
		t.Fatal("read worked after it was stopped")
	}
	// The logout ran on its own context.
	f.done()
}

func TestNoRedfish(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		// A BMC web interface without Redfish.
		"404": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"html": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>Login</body></html>")
		},
		"other json": func(w http.ResponseWriter, r *http.Request) { answer(w, http.StatusOK, `{"status":"ok"}`) },
		// A login page somewhere else.
		"redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://login.example.test/", http.StatusFound)
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(h))
			defer srv.Close()
			tg := collect.BMCTarget{Name: "web", Address: srv.Listener.Addr().String(), Protocol: "redfish", TLS: "insecure", Username: fxUser, Password: fxPass}
			err := readErr(t, tg)
			if collect.ClassOf(err) != collect.Unsupported || !errors.Is(err, ErrNoService) {
				t.Errorf("class %s (%v)", collect.ClassOf(err), err)
			}
		})
	}
}

func TestClosedPort(t *testing.T) {
	// A port that was just open and is closed now refuses.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	err = readErr(t, collect.BMCTarget{Name: "closed", Address: addr, Protocol: "redfish", TLS: "pin", Username: fxUser, Password: fxPass, Pins: newPins()})
	if collect.ClassOf(err) != collect.Unreachable || !errors.Is(err, ErrNoService) {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
}

func TestVerifyMode(t *testing.T) {
	f := newFixture(t, "catfish.json")
	tg := f.target()
	tg.TLS = "verify"
	// The fixture's certificate is not from a CA this system trusts.
	err := readErr(t, tg)
	if collect.ClassOf(err) != collect.Protocol || errors.Is(err, ErrNoService) {
		t.Errorf("class %s (%v)", collect.ClassOf(err), err)
	}
	if logins, _ := f.counts(); logins != 0 {
		t.Error("the password went to a BMC whose certificate is not trusted")
	}
}

func TestNoTokenToAnotherHost(t *testing.T) {
	var leaked atomic.Int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Auth-Token") != "" || r.Header.Get("Authorization") != "" {
			leaked.Add(1)
		}
		answer(w, http.StatusOK, `{}`)
	}))
	defer other.Close()
	f := newFixture(t, "catfish.json")
	f.hook = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/redfish/v1/Chassis/1/Thermal" {
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
			return true
		}
		return false
	}
	res := read(t, f.target(), collect.Status)
	if n := leaked.Load(); n != 0 {
		t.Errorf("the token went to another host %d times", n)
	}
	// The part behind the redirect was not read, the rest was.
	if !res.Partial || res.Facts["bmc.power_state"] != "on" {
		t.Errorf("partial %v, facts %v", res.Partial, res.Facts)
	}
	f.done()
}

func TestBadTargets(t *testing.T) {
	cases := map[string]collect.BMCTarget{
		"no address":    {Address: "", TLS: "pin", Username: "u", Pins: newPins()},
		"bad port":      {Address: "bmc:99999", TLS: "pin", Username: "u", Pins: newPins()},
		"bad scheme":    {Address: "ftp://bmc", TLS: "pin", Username: "u", Pins: newPins()},
		"bad TLS mode":  {Address: "bmc", TLS: "maybe", Username: "u"},
		"no credential": {Address: "127.0.0.1:1", TLS: "insecure"},
	}
	for name, tg := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(nil).Read(context.Background(), tg, collect.Status)
			// Settings to fix, found before anything is sent.
			if collect.ClassOf(err) != collect.NotConfigured {
				t.Errorf("class %s (%v)", collect.ClassOf(err), err)
			}
		})
	}
}
