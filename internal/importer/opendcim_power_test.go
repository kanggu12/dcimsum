package importer

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A chain of panels as openDCIM keeps it, with what the recorded openDCIM does not have: a panel
// under another, one drawn in a zone, one with PDUs in two rooms, one with no label or no place, a
// second feed, poles numbered odd and even, and breakers a circuit cannot be made of.
const odPowerChain = `{
 "DCs": [{"DataCenterID": 1, "Name": "DC-1"}],
 "Zones": [
  {"ZoneID": 1, "DataCenterID": 1, "Description": "Hall 1", "MapX1": 0, "MapY1": 0, "MapX2": 100, "MapY2": 100},
  {"ZoneID": 2, "DataCenterID": 1, "Description": "Hall 2", "MapX1": 200, "MapY1": 0, "MapX2": 300, "MapY2": 100}],
 "Cabinets": [
  {"CabinetID": 1, "DataCenterID": 1, "ZoneID": 1, "Location": "C1", "CabinetHeight": 42},
  {"CabinetID": 2, "DataCenterID": 1, "ZoneID": 2, "Location": "C2", "CabinetHeight": 42}],
 "Panels": [
  {"PanelID": 1, "PanelLabel": "MAIN", "PanelVoltage": 480, "MainBreakerSize": 800, "NumberScheme": "Sequential", "ParentPanelID": 0},
  {"PanelID": 2, "PanelLabel": "SUB-A", "PanelVoltage": 208, "MainBreakerSize": 100, "NumberScheme": "Odd/Even", "ParentPanelID": 1,
   "ParentBreakerName": "7", "MapDataCenterID": 1, "MapX1": 210, "MapY1": 10, "MapX2": 220, "MapY2": 20},
  {"PanelID": 3, "PanelLabel": "SUB-B", "PanelVoltage": 208, "MainBreakerSize": 225, "NumberScheme": "Sequential", "ParentPanelID": 2},
  {"PanelID": 4, "PanelLabel": "", "PanelVoltage": 208, "ParentPanelID": 0},
  {"PanelID": 5, "PanelLabel": "LONE", "PanelVoltage": 208, "ParentPanelID": 0},
  {"PanelID": 6, "PanelLabel": "SPLIT", "PanelVoltage": 208, "MainBreakerSize": 0, "NumberScheme": "Sequential", "ParentPanelID": 0}],
 "Devices": [
  {"DeviceID": 10, "Label": "PDU-1", "DeviceType": "CDU", "Cabinet": 1, "PanelID": 3, "PanelPole": "1", "BreakerSize": 3, "InputAmperage": 30,
   "PanelID2": 2, "PanelPole2": "5"},
  {"DeviceID": 11, "Label": "PDU-2", "DeviceType": "CDU", "Cabinet": 1, "PanelID": 3, "PanelPole": "1", "BreakerSize": 3, "InputAmperage": 30},
  {"DeviceID": 12, "Label": "PDU-3", "DeviceType": "CDU", "Cabinet": 1, "PanelID": 6, "PanelPole": "2", "BreakerSize": 1, "InputAmperage": 16},
  {"DeviceID": 13, "Label": "PDU-4", "DeviceType": "CDU", "Cabinet": 1, "PanelID": 6, "PanelPole": "4", "BreakerSize": 2, "InputAmperage": 0},
  {"DeviceID": 14, "Label": "PDU-5", "DeviceType": "CDU", "Cabinet": 2, "PanelID": 6, "PanelPole": "", "BreakerSize": 1, "InputAmperage": 16},
  {"DeviceID": 15, "Label": "PDU-6", "DeviceType": "CDU", "Cabinet": 1, "PanelID": 99, "PanelPole": "1", "BreakerSize": 1, "InputAmperage": 16},
  {"DeviceID": 16, "Label": "PDU-7", "DeviceType": "CDU", "Cabinet": 2, "PanelID": 1, "PanelPole": "10", "BreakerSize": 3, "InputAmperage": 20}]
}`

func TestOpenDCIMPowerChain(t *testing.T) {
	read := odData(t, odPowerChain).convert()
	d := read.Document
	// The top of the chain feeds the panels under it, also the one two panels down; with a PDU on a
	// breaker of its own it is a panel too, where the PDU is, fed by itself as the source.
	if len(d.PowerSources) != 1 || d.PowerSources[0].Name != "MAIN" || d.PowerSources[0].Kind != "utility" {
		t.Fatalf("%s", asJSON(t, d.PowerSources))
	}
	panels := []string{}
	for _, p := range d.PowerPanels {
		amps := "-"
		if p.Amps != nil {
			amps = fmt.Sprint(*p.Amps)
		}
		panels = append(panels, fmt.Sprintf("%s/%s/%s<%s %dV %sA", p.Site, p.Room, p.Name, p.Source, *p.Volts, amps))
	}
	// SUB-A is drawn inside Hall 2; SUB-B hangs where its PDUs are; SPLIT where most of its are.
	if got := strings.Join(panels, ","); got != "DC-1/Hall 2/MAIN<MAIN 480V 800A,DC-1/Hall 2/SUB-A<MAIN 208V 100A,DC-1/Hall 1/SUB-B<MAIN 208V 225A,DC-1/Hall 1/SPLIT< 208V -A" {
		t.Fatalf("%s", got)
	}
	circuits := []string{}
	for _, k := range d.PowerCircuits {
		circuits = append(circuits, fmt.Sprintf("%s/%s %s [%s] %dV %dA %d %v", k.Room, k.Panel, k.Name, k.Breaker, k.Volts, k.Amps, k.Phases, k.PDUs))
	}
	// Two PDUs on one breaker share it; PDU-1's second feed is a circuit of its own, without it,
	// its poles counted odd and even as SUB-A numbers them.
	want := "Hall 1/SUB-B 1-2-3 [1,2,3] 208V 30A 3 [PDU-1 PDU-2],Hall 2/SUB-A 5-7-9 [5,7,9] 208V 30A 3 [],Hall 1/SPLIT 2 [2] 120V 16A 1 [PDU-3]," +
		"Hall 2/MAIN 10-11-12 [10,11,12] 480V 20A 3 [PDU-7]"
	if got := strings.Join(circuits, ","); got != want {
		t.Fatalf("%s", got)
	}
	if got := strings.Join(problemKeys(read), ","); got != "power panel (id 4): invalid,power panel LONE (id 5): invalid" {
		t.Fatalf("%s", got)
	}
	for _, n := range []struct{ key, says string }{
		{"power panel MAIN (id 1)", "the utility's feed"},
		{"power panel SUB-B (id 3)", "under panel SUB-A (id 2)"},
		{"power panel SUB-A (id 2)", "breaker 7 of panel MAIN"},
		{"power panel SPLIT (id 6)", "in 2 rooms; it is put in Hall 1"},
		{"device PDU-1 (id 10)", "second feed on breaker 5-7-9 of panel SUB-A"},
		{"device PDU-4 (id 13)", "it is on no circuit here"},
		{"device PDU-5 (id 14)", "with no pole"},
		{"device PDU-6 (id 15)", "panel id 99, which it did not list"},
	} {
		if !noteOn(read, n.key, n.says) {
			t.Fatalf("no note on %s saying %q: %s", n.key, n.says, asJSON(t, read.Notes))
		}
	}

	// It all goes in, and a second read changes nothing.
	s := openStore(t)
	res := run(t, s, d, Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	for entity, n := range map[string]int{"power_source": 1, "power_panel": 4, "power_circuit": 4, "pdu_circuit": 4} {
		if c := res.Counts[entity]; c == nil || c.Created != n {
			t.Fatalf("%s: %+v", entity, res.Counts[entity])
		}
	}
	res = run(t, s, odData(t, odPowerChain).convert().Document, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second read: %+v", entity, c)
		}
	}
}

// A breaker's name and poles: in sequence, odd and even, a busway's, one pole, and a pole that is no
// number.
func TestOpenDCIMBreakerPoles(t *testing.T) {
	for _, c := range []struct {
		pole, scheme  string
		size          int64
		name, breaker string
	}{
		{"1", "Sequential", 3, "1-2-3", "1,2,3"},
		{"13", "Odd/Even", 3, "13-15-17", "13,15,17"},
		{"4", "Odd/Even", 2, "4-6", "4,6"},
		{"7", "Busway", 3, "7", "7"},
		{"9", "Sequential", 1, "9", "9"},
		{"A12", "Sequential", 2, "A12", "A12"},
		{strings.Repeat("9", 31), "Busway", 1, strings.Repeat("9", 31), ""},
	} {
		if name, breaker := breakerPoles(c.pole, c.size, c.scheme); name != c.name || breaker != c.breaker {
			t.Fatalf("%s %s %d: %s %s", c.pole, c.scheme, c.size, name, breaker)
		}
	}
}

// The warranty comes over; the days a device was made and put in have no field and are counted in a
// note; a day openDCIM writes for none is none.
func TestOpenDCIMLife(t *testing.T) {
	read := odData(t, `{"Devices": [
  {"DeviceID": 1, "Label": "SRV-1", "DeviceType": "Server", "WarrantyExpire": "2027-03-31", "WarrantyCo": "Vendor Care",
   "MfgDate": "2022-01-10", "InstallDate": "2022-03-01"},
  {"DeviceID": 2, "Label": "SRV-2", "DeviceType": "Server", "WarrantyExpire": "1969-12-31", "WarrantyCo": "", "MfgDate": "1970-01-01",
   "InstallDate": "0000-00-00"},
  {"DeviceID": 3, "Label": "SRV-3", "DeviceType": "Server", "WarrantyExpire": "1970-01-01", "InstallDate": "2023-05-05"}]}`).convert()
	if v := dcimDevice(t, read, "SRV-1"); v.WarrantyEnds != "2027-03-31" || v.SupportContract != "Vendor Care" || !v.Has["warranty_ends"] ||
		!v.Has["support_contract"] || v.BoughtOn != "" || v.Has["bought_on"] || v.Has["support_number"] {
		t.Fatalf("%s", asJSON(t, v))
	}
	for _, name := range []string{"SRV-2", "SRV-3"} {
		if v := dcimDevice(t, read, name); v.WarrantyEnds != "" || v.SupportContract != "" || v.Has["warranty_ends"] || v.Has["support_contract"] {
			t.Fatalf("%s", asJSON(t, v))
		}
	}
	if !noteOn(read, "MfgDate", "1 device has the day it was made") || !noteOn(read, "InstallDate", "2 devices have the day it was installed") {
		t.Fatalf("%s", asJSON(t, read.Notes))
	}
	// An update leaves a day bought kept here as it is: openDCIM has none to give.
	s := openStore(t)
	if res := run(t, s, &Document{Format: Format, Version: Version, Devices: []Device{{Name: "SRV-1", Kind: "server", BoughtOn: "2021-12-01", SupportNumber: "C-42"}}}, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	if res := run(t, s, read.Document, Options{Mode: "update"}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	v := out.Devices[slices.IndexFunc(out.Devices, func(v Device) bool { return v.Name == "SRV-1" })]
	if v.BoughtOn != "2021-12-01" || v.SupportNumber != "C-42" || v.WarrantyEnds != "2027-03-31" || v.SupportContract != "Vendor Care" {
		t.Fatalf("%s", asJSON(t, v))
	}
}

// A patch panel's ports are pairs when every port is one of its Ports, front n and rear -n. Labels
// openDCIM gives by itself say nothing; one of a person's own is left out and said in a note. A panel
// with a port of no pair keeps openDCIM's names.
func TestOpenDCIMPatchPanels(t *testing.T) {
	read := odData(t, `{
 "Devices": [
  {"DeviceID": 1, "Label": "PP-A", "DeviceType": "Patch Panel", "Ports": 2},
  {"DeviceID": 2, "Label": "PP-B", "DeviceType": "Patch Panel", "Ports": 2},
  {"DeviceID": 3, "Label": "PP-C", "DeviceType": "Patch Panel", "Ports": 2},
  {"DeviceID": 4, "Label": "SW", "DeviceType": "Switch", "Ports": 3}],
 "Ports": {
  "1": [{"PortNumber": 1, "Label": "Port1", "ConnectedDeviceID": 4, "ConnectedPort": 1}, {"PortNumber": 2, "Label": "Port 2"},
        {"PortNumber": -1, "Label": "Port1", "ConnectedDeviceID": 2, "ConnectedPort": -2}, {"PortNumber": -2, "Label": "2"}],
  "2": [{"PortNumber": 1, "Label": "Uplink", "ConnectedDeviceID": 4, "ConnectedPort": 3}, {"PortNumber": 2, "Label": "Port2"},
        {"PortNumber": -1, "Label": "Port1"}, {"PortNumber": -2, "Label": "Port2", "ConnectedDeviceID": 1, "ConnectedPort": -1}],
  "3": [{"PortNumber": 1, "Label": "Port1"}, {"PortNumber": 2, "Label": "Port2"}, {"PortNumber": 3, "Label": "Port3"},
        {"PortNumber": -1, "Label": "Port1", "ConnectedDeviceID": 4, "ConnectedPort": 2}, {"PortNumber": -2, "Label": "Port2"}],
  "4": [{"PortNumber": 1, "Label": "eth1", "ConnectedDeviceID": 1, "ConnectedPort": 1}, {"PortNumber": 2, "Label": "eth2", "ConnectedDeviceID": 3, "ConnectedPort": -1},
        {"PortNumber": 3, "Label": "eth3", "ConnectedDeviceID": 2, "ConnectedPort": 1}]}
}`).convert()
	for name, pairs := range map[string]int64{"PP-A": 2, "PP-B": 2} {
		if v := dcimDevice(t, read, name); v.PanelPorts == nil || *v.PanelPorts != pairs || !v.Has["panel_ports"] {
			t.Fatalf("%s", asJSON(t, v))
		}
	}
	if v := dcimDevice(t, read, "PP-C"); v.PanelPorts != nil || v.Has["panel_ports"] {
		t.Fatalf("%s", asJSON(t, v))
	}
	cables := []string{}
	for _, k := range read.Document.Cables {
		cables = append(cables, fmt.Sprintf("%s %s-%s %s", k.A.Device, k.A.Port, k.B.Device, k.B.Port))
	}
	want := "PP-A R1-PP-B R2,PP-A F1-SW eth1,PP-B F1-SW eth3,PP-C Port1 (rear)-SW eth2"
	if got := strings.Join(cables, ","); got != want {
		t.Fatalf("%s", got)
	}
	if !noteOn(read, "device PP-B (id 2)", "1 of its ports has a label of its own; here its ports are F1 to F2") || slices.ContainsFunc(read.Notes, func(n Note) bool { return n.Key == "device PP-A (id 1)" }) {
		t.Fatalf("%s", asJSON(t, read.Notes))
	}
	// The store takes the ends as the ports of the pairs.
	s := openStore(t)
	if res := run(t, s, read.Document, Options{}); !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
}
