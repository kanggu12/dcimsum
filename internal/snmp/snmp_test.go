package snmp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
	"github.com/kanggu12/dcimsum/internal/udptest"
)

// serve runs a pretend device on this container's own loopback until the test ends, and returns how
// to read it.
func serve(t *testing.T, a *agent.Agent) collect.SNMPTarget {
	t.Helper()
	c := udptest.Listen(t)
	go a.Serve(c)
	return collect.SNMPTarget{Address: "127.0.0.1", Port: c.LocalAddr().(*net.UDPAddr).Port, Community: a.Community, Kind: "switch", Scope: collect.Full}
}

// clock is the time of every reading in the tests.
var clock = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func read(t *testing.T, target collect.SNMPTarget) (*collect.Result, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	res, err := (&Reader{now: func() time.Time { return clock }}).Read(ctx, target)
	if res != nil {
		check(t, res)
	}
	return res, err
}

// check holds a result to the facts catalog: every key is one that SNMP tells, every row has the
// catalog's columns and no two rows the same identity.
func check(t *testing.T, res *collect.Result) {
	t.Helper()
	for k, v := range res.Facts {
		f, ok := facts.Lookup(k)
		if !ok || f.Source != "snmp" && !f.SNMP {
			t.Errorf("%s is not a fact SNMP tells", k)
			continue
		}
		if _, both := res.Missing[k]; both {
			t.Errorf("%s is both there and missing", k)
		}
		if f.Type != facts.Table {
			continue
		}
		seen := map[any]bool{}
		for _, r := range v.([]any) {
			m := r.(map[string]any)
			if len(m) != len(f.Columns) {
				t.Errorf("%s: a row has %d columns, the catalog %d: %v", k, len(m), len(f.Columns), m)
			}
			for _, c := range f.Columns {
				if _, ok := m[c.Key]; !ok {
					t.Errorf("%s: a row has no %s", k, c.Key)
				}
			}
			if seen[m[f.Identity]] {
				t.Errorf("%s has two rows called %v", k, m[f.Identity])
			}
			seen[m[f.Identity]] = true
		}
	}
	for k := range res.Missing {
		if f, ok := facts.Lookup(k); !ok || f.Source != "snmp" && !f.SNMP {
			t.Errorf("missing %s is not a fact SNMP tells", k)
		}
	}
	if _, err := json.Marshal(res.Facts); err != nil {
		t.Errorf("the facts cannot be written: %v", err)
	}
}

// at is the row of a table with an identity.
func at(t *testing.T, res *collect.Result, key, id string) map[string]any {
	t.Helper()
	f, _ := facts.Lookup(key)
	rows, _ := res.Facts[key].([]any)
	for _, r := range rows {
		if m := r.(map[string]any); fmt.Sprint(m[f.Identity]) == id {
			return m
		}
	}
	t.Fatalf("%s has no row %s: %v", key, id, rows)
	return nil
}

// has compares some cells of a row.
func has(t *testing.T, row map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if !reflect.DeepEqual(row[k], v) {
			t.Errorf("%s is %#v, want %#v in %v", k, row[k], v, row)
		}
	}
}

func class(err error) string {
	var e *collect.Error
	if errors.As(err, &e) {
		return e.Class
	}
	return fmt.Sprint(err)
}

func leaf() *agent.Switch {
	return &agent.Switch{
		Name: "leaf-01", Serial: "EXL0001", Ports: 48, MAC: "02:10:01", Seconds: 1_000_000, PoE: true,
		Learned: map[int][]string{
			1:              {"020000000101"},
			2:              {"020000000201", "020000000202"},
			agent.ChannelA: many(200),
		},
		Neighbors: map[int]agent.Neighbor{
			3:  {Name: "srv-03", Port: "ens1f0", PortDescr: "ens1f0", MAC: "020000000301", Address: [4]byte{192, 0, 2, 33}},
			46: {Name: "spine-01", Port: "Ethernet1/1", PortDescr: "to leaf-01", MAC: "021099000001"},
			47: {Name: "spine-01", Port: "Ethernet1/2", MAC: "021099000001"},
		},
	}
}

// many makes addresses.
func many(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("0200aa%06x", i)
	}
	return out
}

func TestSwitch(t *testing.T) {
	a := &agent.Agent{Community: "public-in-the-lab", Values: leaf().Values()}
	res, err := read(t, serve(t, a))
	if err != nil {
		t.Fatal(err)
	}
	f := res.Facts
	has(t, f, map[string]any{
		"os.hostname": "leaf-01", "system.manufacturer": "Example Networks", "system.product": "EX-48Y8C", "system.serial": "EXL0001", "snmp.firmware": "7.4(2)",
		"snmp.location": "Row A", "snmp.object_id": "1.3.6.1.4.1.99999.1.48", "uptime.seconds": int64(1_000_000), "switch.poe_watts": 31.0, "switch.poe_budget_watts": 370.0,
	})
	has(t, at(t, res, "net.interfaces", "Ethernet1/1"), map[string]any{
		"mac": "02:10:01:00:00:01", "state": "up", "speed_mbps": int64(25000), "duplex": "full", "mtu": int64(9216), "kind": "", "master": "",
	})
	has(t, at(t, res, "net.interfaces", "Ethernet1/46"), map[string]any{"master": "Port-Channel1"})
	has(t, at(t, res, "net.interfaces", "Port-Channel1"), map[string]any{"kind": "bond", "speed_mbps": int64(50000)})
	has(t, at(t, res, "net.interfaces", "Vlan10"), map[string]any{"kind": "vlan", "addresses": []any{"198.51.100.1/25"}})
	has(t, at(t, res, "net.interfaces", "Management0"), map[string]any{"addresses": []any{"192.0.2.10/24"}})
	has(t, at(t, res, "switch.ports", "Ethernet1/1"), map[string]any{"alias": "port 1", "admin_state": "up", "last_change": "2026-12-07T22:13:21Z"})
	has(t, at(t, res, "switch.ports", "Ethernet1/48"), map[string]any{"admin_state": "down"})
	has(t, at(t, res, "switch.ports", "Port-Channel1"), map[string]any{"last_change": ""})

	// LLDP, whose numbers are not those of the interfaces.
	has(t, at(t, res, "lldp.neighbors", "Ethernet1/3"), map[string]any{"system_name": "srv-03", "port_id": "ens1f0", "mgmt_address": "192.0.2.33", "chassis_id": "02:00:00:00:03:01"})
	has(t, at(t, res, "lldp.neighbors", "Ethernet1/46"), map[string]any{"system_name": "spine-01", "port_id": "Ethernet1/1", "port_description": "to leaf-01"})
	if len(res.Neighbors) != 3 {
		t.Errorf("neighbors: %v", res.Neighbors)
	}

	has(t, at(t, res, "switch.vlans", "10"), map[string]any{"name": "servers"})
	has(t, at(t, res, "switch.port_vlans", "Ethernet1/1"), map[string]any{"vlan": int64(20), "tagged": ""})
	has(t, at(t, res, "switch.port_vlans", "Port-Channel1"), map[string]any{"vlan": int64(0), "tagged": "10,20"})
	has(t, at(t, res, "switch.macs", "Ethernet1/2"), map[string]any{"macs": int64(2), "vlans": "10"})
	has(t, at(t, res, "switch.macs", "Port-Channel1"), map[string]any{"macs": int64(200), "vlans": "20"})
	// The port channel has too many to be where something is plugged in: counted, not kept.
	if len(res.MACs) != 3 || res.MACs[0].Port != "Ethernet1/1" || res.MACs[0].MAC != "02:00:00:00:01:01" || res.MACs[0].VLAN != 20 {
		t.Errorf("addresses: %v", res.MACs)
	}

	has(t, at(t, res, "switch.poe", "Ethernet1/1"), map[string]any{"state": "delivering", "class": int64(4)})
	has(t, at(t, res, "switch.poe", "Ethernet1/4"), map[string]any{"state": "searching", "class": int64(0)})
	has(t, at(t, res, "snmp.parts", "PowerSupply1"), map[string]any{"class": "power_supply", "model": "PS-650", "serial": "EXL0001P1"})
	has(t, at(t, res, "snmp.sensors", "Inlet Temp"), map[string]any{"kind": "temperature", "value": 24.3, "unit": "celsius"})
	has(t, at(t, res, "snmp.sensors", "Fan1 Speed"), map[string]any{"kind": "fan", "value": 7200.0, "unit": "rpm"})
	has(t, at(t, res, "snmp.sensors", "PowerSupply1 Output Power"), map[string]any{"kind": "power", "value": 184.5})
	has(t, at(t, res, "snmp.sensors", "Ethernet1/1 Rx Power"), map[string]any{"kind": "other", "value": -3.12, "unit": "dBm"})
	if n := len(f["snmp.sensors"].([]any)); n != 4 {
		t.Errorf("a sensor without a value is listed: %d", n)
	}

	// The traffic is the counters of what is up: sockets and port channels, not the VLAN's.
	if res.Counters == nil || len(res.Counters.Net) != 7 || res.Counters.Net["Ethernet1/2"].TxBytes != 4e9 {
		t.Errorf("counters: %+v", res.Counters)
	}
	if strings.Contains(string(res.Raw), "public-in-the-lab") || !strings.Contains(string(res.Raw), `"leaf-01"`) {
		t.Error("the raw output has the community, or not the answers")
	}
}

func TestShortReading(t *testing.T) {
	a := &agent.Agent{Community: "c", Values: leaf().Values()}
	target := serve(t, a)
	target.Scope = collect.Status
	res, err := read(t, target)
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"net.interfaces", "switch.ports", "snmp.sensors", "uptime.seconds"} {
		if _, ok := res.Facts[k]; !ok {
			t.Errorf("a short reading has no %s", k)
		}
	}
	has(t, at(t, res, "snmp.sensors", "Fan1 Speed"), map[string]any{"value": 7200.0})
	for _, k := range []string{"system.serial", "lldp.neighbors", "switch.macs"} {
		if _, ok := res.Facts[k]; ok || res.Missing[k] != "" {
			t.Errorf("a short reading has to do with %s", k)
		}
	}
	if res.MACs != nil || res.Neighbors != nil {
		t.Error("a short reading would replace the addresses and the neighbors")
	}
}

// TestVersion3 reads with every protocol: each hash, and each cipher.
func TestVersion3(t *testing.T) {
	for _, u := range []agent.User{
		{Name: "nobody"},
		{Name: "signed", Auth: "md5", AuthPassword: "auth-password"},
		{Name: "signed", Auth: "sha", AuthPassword: "auth-password"},
		{Name: "signed", Auth: "sha224", AuthPassword: "auth-password"},
		{Name: "both", Auth: "md5", AuthPassword: "auth-password", Priv: "des", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha", AuthPassword: "auth-password", Priv: "aes", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha", AuthPassword: "auth-password", Priv: "aes256", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha", AuthPassword: "auth-password", Priv: "aes256c", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha256", AuthPassword: "auth-password", Priv: "aes192", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha384", AuthPassword: "auth-password", Priv: "aes192c", PrivPassword: "priv-password"},
		{Name: "both", Auth: "sha512", AuthPassword: "auth-password", Priv: "aes256", PrivPassword: "priv-password"},
	} {
		t.Run(u.Name+" "+u.Auth+" "+u.Priv, func(t *testing.T) {
			t.Parallel()
			target := serve(t, &agent.Agent{Users: []agent.User{u}, Values: leaf().Values()})
			target.User = &collect.SNMPUser{Name: u.Name, AuthProtocol: u.Auth, AuthPassword: u.AuthPassword, PrivProtocol: u.Priv, PrivPassword: u.PrivPassword}
			res, err := read(t, target)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Facts["net.interfaces"].([]any)) != 52 || len(res.Neighbors) != 3 {
				t.Errorf("not everything was read: %v", res.Missing)
			}
		})
	}
}

func TestRefusals(t *testing.T) {
	user := agent.User{Name: "reader", Auth: "sha", AuthPassword: "auth-password", Priv: "aes", PrivPassword: "priv-password"}
	for _, c := range []struct {
		name, class, says string
		change            func(t *collect.SNMPTarget)
	}{
		{"another community", collect.Unreachable, "another community", func(t *collect.SNMPTarget) { t.User, t.Community = nil, "wrong" }},
		{"no such user", collect.AuthFailed, "does not know this user", func(t *collect.SNMPTarget) { t.User.Name = "other" }},
		{"wrong authentication password", collect.AuthFailed, "authentication password", func(t *collect.SNMPTarget) { t.User.AuthPassword = "not-the-password" }},
		{"another hash", collect.AuthFailed, "authentication password or protocol", func(t *collect.SNMPTarget) { t.User.AuthProtocol = "sha256" }},
		{"wrong privacy password", collect.AuthFailed, "could not decrypt", func(t *collect.SNMPTarget) { t.User.PrivPassword = "not-the-password" }},
		{"not encrypted", collect.AuthFailed, "signed or encrypted", func(t *collect.SNMPTarget) { t.User.PrivProtocol, t.User.PrivPassword = "", "" }},
		{"nothing there", collect.Unreachable, "nothing answers SNMP", func(t *collect.SNMPTarget) { t.Port = 9 }},
		{"no such name", collect.Unreachable, "no address", func(t *collect.SNMPTarget) { t.Address = "no-such-switch.invalid" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			target := serve(t, &agent.Agent{Community: "right", Users: []agent.User{user}, Values: leaf().Values()})
			target.User = &collect.SNMPUser{Name: "reader", AuthProtocol: "sha", AuthPassword: "auth-password", PrivProtocol: "aes", PrivPassword: "priv-password"}
			c.change(&target)
			res, err := read(t, target)
			if res != nil || class(err) != c.class || !strings.Contains(err.Error(), c.says) {
				t.Errorf("%v (%s), want %s with %q", err, class(err), c.class, c.says)
			}
			if err != nil && (strings.Contains(err.Error(), "password\"") || strings.Contains(err.Error(), "not-the-password") || strings.Contains(err.Error(), "wrong")) {
				t.Errorf("the words have a secret: %v", err)
			}
		})
	}
}

// TestSilence is a device that does not answer: the run ends, in the time three questions take.
func TestSilence(t *testing.T) {
	t.Parallel()
	a := &agent.Agent{Community: "c", Values: leaf().Values(), Fault: func(int, string, int) agent.Fault { return agent.Silent }}
	target := serve(t, a)
	start := time.Now()
	res, err := read(t, target)
	if res != nil || class(err) != collect.Unreachable || time.Since(start) > 15*time.Second {
		t.Errorf("%v %v after %v", res, err, time.Since(start))
	}
	if n := a.Asked(); n > 2*tries {
		t.Errorf("it was asked %d times", n)
	}
}

// TestStopped is a run that is stopped while it waits.
func TestStopped(t *testing.T) {
	t.Parallel()
	target := serve(t, &agent.Agent{Community: "c", Values: leaf().Values(), Fault: func(int, string, int) agent.Fault { return agent.Silent }})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := New().Read(ctx, target); err == nil || time.Since(start) > time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

// TestCutHalfway is a device that falls silent in the middle of a table: what it said before is
// kept, and the table it was in is not told by halves.
func TestCutHalfway(t *testing.T) {
	t.Parallel()
	a := &agent.Agent{Community: "c", Values: leaf().Values()}
	gone := false
	a.Fault = func(_ int, name string, _ int) agent.Fault {
		// The second question into the table of learned addresses, and all after it.
		gone = gone || strings.HasPrefix(name, "1.3.6.1.2.1.17.7.1.2.2.1.2.")
		if gone {
			return agent.Silent
		}
		return agent.Fine
	}
	res, err := read(t, serve(t, a))
	if class(err) != collect.Timeout || res == nil || !res.Partial {
		t.Fatalf("%v %v", res, err)
	}
	has(t, res.Facts, map[string]any{"system.serial": "EXL0001"})
	if res.Missing["switch.macs"] == "" || res.Facts["switch.macs"] != nil || res.MACs != nil {
		t.Errorf("half a table is told: %v %v", res.Missing, res.MACs)
	}
	if len(res.Neighbors) != 3 {
		t.Error("what was read before is gone")
	}
}

// TestRepeating is a broken agent that answers with the same row for ever.
func TestRepeating(t *testing.T) {
	t.Parallel()
	a := &agent.Agent{Community: "c", Values: leaf().Values()}
	a.Fault = func(_ int, name string, _ int) agent.Fault {
		if strings.HasPrefix(name, "1.3.6.1.2.1.17.7.1.2.2.1.2") {
			return agent.Repeat
		}
		return agent.Fine
	}
	start := time.Now()
	res, err := read(t, serve(t, a))
	if class(err) != collect.Protocol || !strings.Contains(err.Error(), "repeats itself") || res == nil || !res.Partial || time.Since(start) > 10*time.Second {
		t.Fatalf("%v after %v", err, time.Since(start))
	}
	if a.Asked() > 200 {
		t.Errorf("it was asked %d times", a.Asked())
	}
	if res.Facts["switch.macs"] != nil || res.Facts["net.interfaces"] == nil {
		t.Error("the rest is not told, or the repeated table is")
	}
}

// TestChokes are devices that cannot answer long, or not one table.
func TestChokes(t *testing.T) {
	t.Parallel()
	for name, fault := range map[string]func(n int, name string, rows int) agent.Fault{
		// Answers of many rows are lost on the way.
		"long answers are lost": func(_ int, _ string, rows int) agent.Fault {
			if rows > fewRows {
				return agent.Silent
			}
			return agent.Fine
		},
		"too big": func(_ int, _ string, rows int) agent.Fault {
			if rows > 2 {
				return agent.TooBig
			}
			return agent.Fine
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := read(t, serve(t, &agent.Agent{Community: "c", Values: leaf().Values(), Fault: fault}))
			if err != nil || len(res.MACs) != 3 {
				t.Errorf("%v", err)
			}
		})
	}
	t.Run("one table", func(t *testing.T) {
		t.Parallel()
		// No answer in the list of parts, and the rest as it should be.
		res, err := read(t, serve(t, &agent.Agent{Community: "c", Values: leaf().Values(), Fault: func(_ int, name string, _ int) agent.Fault {
			if strings.HasPrefix(name, "1.3.6.1.2.1.47.") {
				return agent.Silent
			}
			return agent.Fine
		}}))
		if err == nil || res == nil || len(res.MACs) != 3 || res.Missing["system.serial"] != failed {
			t.Errorf("%v %v", err, res)
		}
	})
	t.Run("not SNMP", func(t *testing.T) {
		t.Parallel()
		res, err := read(t, serve(t, &agent.Agent{Community: "c", Values: leaf().Values(), Fault: func(int, string, int) agent.Fault { return agent.Garbage }}))
		if res != nil || err == nil {
			t.Errorf("%v %v", res, err)
		}
	})
	t.Run("sees nothing", func(t *testing.T) {
		t.Parallel()
		res, err := read(t, serve(t, &agent.Agent{Community: "c", Values: agent.NewValues().Int("1.3.6.1.4.1.1.1.0", 1)}))
		if res != nil || class(err) != collect.Permission {
			t.Errorf("%v %v", res, err)
		}
	})
}

// TestLargeTables is a core switch: hundreds of ports and tens of thousands of addresses.
func TestLargeTables(t *testing.T) {
	t.Parallel()
	s := leaf()
	s.Ports = 512
	s.Learned[agent.ChannelA] = many(40_000)
	a := &agent.Agent{Community: "c", Values: s.Values()}
	start := time.Now()
	res, err := read(t, serve(t, a))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d questions, %v, %d bytes kept", a.Asked(), time.Since(start), len(res.Raw))
	has(t, at(t, res, "switch.macs", "Port-Channel1"), map[string]any{"macs": int64(40_000)})
	if len(res.MACs) != 3 || len(res.Raw) > maxRaw+200 {
		t.Errorf("%d addresses, %d bytes", len(res.MACs), len(res.Raw))
	}
	// Past the bound the table is left out: cut short, a port to another switch would look like
	// one with a server.
	s.Learned[agent.ChannelA] = many(maxMACs + 10)
	res, err = read(t, serve(t, &agent.Agent{Community: "c", Values: s.Values()}))
	if class(err) != collect.Protocol || res == nil || res.Facts["switch.macs"] != nil || res.MACs != nil || !strings.Contains(err.Error(), "more rows than are read") {
		t.Errorf("a table past the bound: %v", err)
	}
}

// TestCisco is a switch with a table for each VLAN.
func TestCisco(t *testing.T) {
	user := agent.User{Name: "reader", Auth: "sha", AuthPassword: "auth-password", Priv: "aes", PrivPassword: "priv-password"}
	make := func() *agent.Agent {
		v := agent.NewValues()
		v.Text("1.3.6.1.2.1.1.1.0", "Cisco IOS Software").OID("1.3.6.1.2.1.1.2.0", "1.3.6.1.4.1.9.1.2694").Ticks("1.3.6.1.2.1.1.3.0", 100000).Text("1.3.6.1.2.1.1.5.0", "access-01")
		for i, n := range []string{"GigabitEthernet1/0/1", "GigabitEthernet1/0/2"} {
			v.Text(fmt.Sprintf("1.3.6.1.2.1.2.2.1.2.%d", 10101+i), n).Int(fmt.Sprintf("1.3.6.1.2.1.2.2.1.3.%d", 10101+i), 6).Int(fmt.Sprintf("1.3.6.1.2.1.2.2.1.8.%d", 10101+i), 1)
			v.Text(fmt.Sprintf("1.3.6.1.2.1.31.1.1.1.1.%d", 10101+i), fmt.Sprintf("Gi1/0/%d", i+1))
		}
		for _, id := range []int{1, 10, 1002} {
			v.Text(fmt.Sprintf("1.3.6.1.4.1.9.9.46.1.3.1.1.4.1.%d", id), "vlan")
		}
		// VLAN 1 is there and has nothing in it.
		ten := agent.NewValues().Int("1.3.6.1.2.1.17.1.4.1.2.2", 10102).Int("1.3.6.1.2.1.17.4.3.1.2.2.0.0.0.2.1", 2)
		return &agent.Agent{Community: "c", Users: []agent.User{user}, Values: v, Contexts: map[string]*agent.Values{"1": agent.NewValues(), "10": ten}}
	}
	for _, v3 := range []bool{false, true} {
		target := serve(t, make())
		if v3 {
			target.User = &collect.SNMPUser{Name: "reader", AuthProtocol: "sha", AuthPassword: "auth-password", PrivProtocol: "aes", PrivPassword: "priv-password"}
		}
		res, err := read(t, target)
		if err != nil {
			t.Fatal(err)
		}
		if len(res.MACs) != 1 || res.MACs[0].Port != "Gi1/0/2" || res.MACs[0].MAC != "02:00:00:00:02:01" || res.MACs[0].VLAN != 10 {
			t.Errorf("version 3 %v: %v", v3, res.MACs)
		}
		has(t, res.Facts, map[string]any{"system.manufacturer": "Cisco"})
	}
}

func TestPDUs(t *testing.T) {
	pdu := func(t *testing.T, v *agent.Values) collect.SNMPTarget {
		target := serve(t, &agent.Agent{Community: "c", Values: v})
		target.Kind = "pdu"
		return target
	}
	t.Run("APC", func(t *testing.T) {
		res, err := read(t, pdu(t, agent.APC("pdu-01", "5A0001", 4120, 60)))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"system.manufacturer": "APC", "system.product": "AP8853", "system.serial": "5A0001", "snmp.firmware": "v7.1.2", "pdu.power_watts": 4120.0, "pdu.current_amps": 6.3})
		has(t, at(t, res, "pdu.outlets", "2"), map[string]any{"name": "Outlet 2", "state": "on", "current_amps": 0.5, "power_watts": 110.0})
		has(t, at(t, res, "pdu.outlets", "8"), map[string]any{"state": "off"})
		// The rating of the phases is the unit's (rPDU2DevicePropertiesMaxPhaseCurrentRating), and a bank has
		// that of its breaker (rPDU2BankPropertiesBreakerRating).
		has(t, at(t, res, "pdu.loads", "Total"), map[string]any{"kind": "input", "power_watts": 4120.0, "status": "ok", "load_percent": 47.9})
		has(t, at(t, res, "pdu.loads", "Phase 3"), map[string]any{"kind": "phase", "current_amps": 6.3, "rated_amps": 16.0, "load_percent": 39.4, "voltage": 230.0, "status": "warning"})
		has(t, at(t, res, "pdu.loads", "Bank 1"), map[string]any{"kind": "breaker", "current_amps": 3.0, "rated_amps": 10.0, "load_percent": 30.0, "status": "ok"})
		has(t, at(t, res, "env.sensors", "Cold aisle temperature"), map[string]any{"probe": "Cold aisle", "value": 23.1, "kind": "temperature", "status": "ok"})
		has(t, at(t, res, "env.sensors", "Cold aisle humidity"), map[string]any{"value": 41.0, "unit": "percent"})
		if n := len(res.Facts["env.sensors"].([]any)); n != 2 {
			t.Errorf("%d sensors", n)
		}
	})
	t.Run("APC before rPDU2", func(t *testing.T) {
		res, err := read(t, pdu(t, agent.OldAPC("pdu-02", "ZA0002")))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"system.product": "AP7922", "system.serial": "ZA0002", "snmp.firmware": "v3.7.3", "pdu.power_watts": 1840.0, "pdu.current_amps": 8.2})
		has(t, at(t, res, "pdu.loads", "Bank 2"), map[string]any{"current_amps": 12.4, "status": "warning"})
		has(t, at(t, res, "pdu.outlets", "1"), map[string]any{"name": "srv-1", "state": "on", "current_amps": nil, "power_watts": nil})
		has(t, at(t, res, "pdu.outlets", "2"), map[string]any{"state": "off"})
	})
	t.Run("Raritan", func(t *testing.T) {
		res, err := read(t, pdu(t, agent.Raritan("pdu-03", "QJ0003")))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"system.manufacturer": "Raritan", "system.product": "PX3-5902V", "system.serial": "QJ0003", "snmp.firmware": "4.2.0.5-50274", "pdu.power_watts": 4310.0, "pdu.current_amps": 7.4})
		has(t, at(t, res, "pdu.outlets", "4"), map[string]any{"state": "off", "current_amps": 2.0, "power_watts": 460.0})
		// overCurrentProtectorRatedCurrent is text: 20A.
		has(t, at(t, res, "pdu.loads", "Breaker C2"), map[string]any{"current_amps": 19.0, "rated_amps": 20.0, "load_percent": 95.0, "status": "warning"})
		has(t, at(t, res, "pdu.loads", "L2"), map[string]any{"kind": "phase", "current_amps": 6.2, "rated_amps": 32.0, "voltage": 231.0, "status": "ok"})
		has(t, at(t, res, "env.sensors", "Hot aisle"), map[string]any{"value": 28.4, "status": "warning"})
		has(t, at(t, res, "env.sensors", "Floor"), map[string]any{"kind": "water", "value": nil, "state": "dry", "status": "ok"})
	})
	t.Run("another maker", func(t *testing.T) {
		res, err := read(t, pdu(t, agent.PlainPDU("pdu-04")))
		if err != nil {
			t.Fatal(err)
		}
		has(t, res.Facts, map[string]any{"pdu.power_watts": 2120.0, "pdu.current_amps": 9.3, "system.manufacturer": "Example Power"})
		has(t, at(t, res, "snmp.sensors", "Breaker B Power"), map[string]any{"value": 920.0})
		if res.Missing["pdu.outlets"] != unsupported {
			t.Errorf("missing: %v", res.Missing)
		}
	})
	t.Run("short", func(t *testing.T) {
		target := pdu(t, agent.APC("pdu-01", "5A0001", 4120, 60))
		target.Scope = collect.Status
		res, err := read(t, target)
		if err != nil || res.Facts["pdu.power_watts"] != 4120.0 || res.Facts["pdu.outlets"] == nil || res.Facts["system.serial"] != nil {
			t.Errorf("%v %v", err, res.Facts)
		}
	})
}
