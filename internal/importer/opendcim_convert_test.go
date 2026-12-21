package importer

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// odData is a small openDCIM, as fetch leaves it, for the cases the recorded one does not have.
func odData(t *testing.T, raw string) *opendcimData {
	t.Helper()
	var in struct {
		Weights    string
		DCs        []odDataCenter
		Zones      []odZone
		Rows       []odRow
		Cabinets   []odCabinet
		Templates  []odTemplate
		Devices    []odDevice
		Panels     []odPanel
		Ports      map[int64][]odPort
		PowerPorts map[int64][]odPowerPort
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	d := &opendcimData{weights: in.Weights, dcs: in.DCs, zones: in.Zones, rows: in.Rows, cabinets: in.Cabinets, templates: in.Templates,
		devices: in.Devices, panels: in.Panels, ports: in.Ports, powerPorts: in.PowerPorts, powerRead: map[int64]bool{}}
	if d.weights == "" {
		d.weights = "lb"
	}
	if d.ports == nil {
		d.ports = map[int64][]odPort{}
	}
	if d.powerPorts == nil {
		d.powerPorts = map[int64][]odPowerPort{}
	}
	for id := range d.powerPorts {
		d.powerRead[id] = true
	}
	return d
}

func problemKeys(read *OpenDCIMRead) []string {
	var out []string
	for _, p := range read.Problems {
		out = append(out, p.Key+": "+p.Code)
	}
	return out
}

func noteOn(read *OpenDCIMRead, key, says string) bool {
	return slices.ContainsFunc(read.Notes, func(n Note) bool { return n.Key == key && strings.Contains(n.Message, says) })
}

// PHP writes a number as a number or as text, and null for none; a label of digits can be a number.
func TestOpenDCIMValues(t *testing.T) {
	var v struct {
		A, B, C, D, E dnum
		F, G, H       dtext
	}
	if err := json.Unmarshal([]byte(`{"A":"42","B":3.5,"C":null,"D":"","E":"n/a","F":17,"G":null,"H":" x "}`), &v); err != nil {
		t.Fatal(err)
	}
	if v.A != 42 || v.B != 3.5 || v.C != 0 || v.D != 0 || v.E != 0 || v.F != "17" || v.G != "" || v.H.s() != "x" {
		t.Fatalf("%+v", v)
	}
	if err := json.Unmarshal([]byte(`{"F":{"a":1}}`), &v); err == nil {
		t.Fatal("an object was read as a text")
	}
	// A list comes as an array, as an object keyed by id in the order of the ids, or as [].
	for raw, want := range map[string][]int64{`[{"ZoneID":2},{"ZoneID":1}]`: {2, 1}, `{"10":{"ZoneID":10},"9":{"ZoneID":9},"-1":{"ZoneID":-1}}`: {-1, 9, 10}, `[]`: nil, `null`: nil} {
		got, err := listOf[odZone]([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, z := range got {
			ids = append(ids, z.ZoneID.int())
		}
		if !slices.Equal(ids, want) {
			t.Fatalf("%s: %v", raw, ids)
		}
	}
}

func TestOpenDCIMWords(t *testing.T) {
	for name, want := range map[string]string{"LC": "fiber", "LC/UPC": "fiber", "SC-SC": "fiber", "MPO-12": "fiber", "Fiber": "fiber",
		"RJ45": "copper", "CAT6": "copper", "CAT5e": "copper", "SFP+ DAC": "dac", "Twinax": "dac", "AOC": "aoc", "QSFP28": "", "": "", "Console": ""} {
		if got := connectorKind(name); got != want {
			t.Fatalf("%s: %q", name, got)
		}
	}
	for label, want := range map[string]string{"": "PSU2", "2": "PSU2", "Power Connection 2": "PSU2", "power connection 2": "PSU2", "PS-B": "PS-B", "1": "1"} {
		if got := psuName(label, 2); got != want {
			t.Fatalf("%q: %q", label, got)
		}
	}
	for _, tc := range []struct {
		label string
		n     int64
		want  string
	}{{"eth0", 1, "eth0"}, {"", 3, "Port 3"}, {"Port3", -3, "Port3 (rear)"}, {"", -2, "Port 2 (rear)"}} {
		if got := portName(tc.label, tc.n); got != tc.want {
			t.Fatalf("%+v: %q", tc, got)
		}
	}
}

// Names openDCIM allows twice, or not at all, are problems or renamed rooms; cabinets in no zone
// go to the only zone; weights in kilograms are kept.
func TestOpenDCIMNames(t *testing.T) {
	read := odData(t, `{"Weights":"kg",
		"DCs":[{"DataCenterID":1,"Name":"Main"},{"DataCenterID":2,"Name":"main"},{"DataCenterID":3,"Name":""},{"DataCenterID":4,"Name":"Edge"}],
		"Zones":[{"ZoneID":1,"DataCenterID":1,"Description":"Hall"},{"ZoneID":2,"DataCenterID":1,"Description":"hall"},{"ZoneID":3,"DataCenterID":1,"Description":""},
			{"ZoneID":4,"DataCenterID":4,"Description":"Only"}],
		"Cabinets":[{"CabinetID":1,"DataCenterID":1,"ZoneID":1,"Location":"R1","CabinetHeight":42,"MaxWeight":500},
			{"CabinetID":2,"DataCenterID":2,"Location":"R2"},
			{"CabinetID":3,"DataCenterID":4,"Location":"E1"},
			{"CabinetID":4,"DataCenterID":4,"ZoneID":4,"Location":"e1"},
			{"CabinetID":5,"DataCenterID":1,"ZoneID":1,"Location":""},
			{"CabinetID":6,"DataCenterID":1,"ZoneID":3,"Location":"R6","CabinetHeight":200}],
		"Devices":[{"DeviceID":1,"Label":"a","Cabinet":2},{"DeviceID":2,"Label":"","DeviceType":"Server","Cabinet":1,"Position":3},
			{"DeviceID":3,"Label":"b","Cabinet":1,"Position":1,"Height":1,"Status":"Burn-in","Weight":12.5}]}`).convert()
	if want := []string{"data center main (id 2): taken", "data center (id 3): invalid", "cabinet R2 (id 2): not_found", "cabinet (id 5): invalid",
		"cabinet e1 (id 4): taken", "device a (id 1): not_found", "device (id 2): invalid"}; !slices.Equal(problemKeys(read), want) {
		t.Fatalf("%v", problemKeys(read))
	}
	rooms := []string{}
	for _, r := range read.Document.Rooms {
		rooms = append(rooms, r.Site+"/"+r.Name)
	}
	if want := []string{"Main/Hall (zone 1)", "Main/hall (zone 2)", "Main/Zone 3", "Edge/Only"}; !slices.Equal(rooms, want) {
		t.Fatalf("%v", rooms)
	}
	// E1 is in no zone, and Edge has one: E1 goes in it, where e1 then has its name.
	if k := dcimRack(t, read, "E1"); k.Room != "Only" {
		t.Fatalf("%s", asJSON(t, k))
	}
	if k := dcimRack(t, read, "R1"); *k.MaxWeightKG != 500 || k.HeightU != 42 {
		t.Fatalf("%s", asJSON(t, k))
	}
	if k := dcimRack(t, read, "R6"); k.HeightU != 0 || !noteOn(read, "cabinet R6 (id 6)", "200 units high") {
		t.Fatalf("%s %s", asJSON(t, k), asJSON(t, read.Notes))
	}
	if v := dcimDevice(t, read, "b"); v.Status != "active" || *v.WeightKG != 12.5 || !noteOn(read, "status Burn-in", "1 device has openDCIM's status Burn-in") {
		t.Fatalf("%s", asJSON(t, v))
	}
	if !strings.Contains(read.Problems[6].Message, "it is a Server in cabinet R1, position 3") {
		t.Fatal(read.Problems[6].Message)
	}
}

// Units from the top, a chassis with devices in its front and rear slots, one with more slots than
// dcimsum puts side by side, and PDUs on breakers that say nothing of their phases.
func TestOpenDCIMUnitsAndSlots(t *testing.T) {
	read := odData(t, `{
		"DCs":[{"DataCenterID":1,"Name":"DC"}],
		"Cabinets":[{"CabinetID":1,"DataCenterID":1,"Location":"T","CabinetHeight":42,"U1Position":"Top"}],
		"Templates":[{"TemplateID":1,"Height":10,"ChassisSlots":4,"RearChassisSlots":2}],
		"Devices":[{"DeviceID":1,"Label":"top2u","Cabinet":1,"Position":2,"Height":2},
			{"DeviceID":2,"Label":"chassis","Cabinet":1,"Position":20,"Height":10,"TemplateID":1,"DeviceType":"Chassis"},
			{"DeviceID":3,"Label":"front-b","Cabinet":1,"ParentDevice":2,"Position":3,"Height":1},
			{"DeviceID":4,"Label":"front-a","Cabinet":1,"ParentDevice":2,"Position":1,"Height":1},
			{"DeviceID":5,"Label":"rear-a","Cabinet":1,"ParentDevice":2,"Position":2,"Height":1,"BackSide":1},
			{"DeviceID":6,"Label":"wide","Cabinet":1,"Position":30,"Height":1,"ChassisSlots":30},
			{"DeviceID":7,"Label":"wide-node","Cabinet":1,"ParentDevice":6,"Position":1},
			{"DeviceID":8,"Label":"pdu-0","Cabinet":1,"DeviceType":"CDU","InputAmperage":16,"PanelID":1,"BreakerSize":0},
			{"DeviceID":9,"Label":"pdu-x","Cabinet":1,"DeviceType":"CDU","InputAmperage":16,"PanelID":9,"BreakerSize":3,"PowerSupplyCount":24}],
		"Panels":[{"PanelID":1,"PanelLabel":"P1","PanelVoltage":230}]}`).convert()
	// Numbered from the top, a 2U device at position 2 takes units 1 and 2 from the top: 41 and 42.
	if v := dcimDevice(t, read, "top2u"); *v.PositionU != 41 || *v.HeightU != 2 {
		t.Fatalf("%s", asJSON(t, v))
	}
	// The chassis at position 20 (its lowest unit from the top), 10 high: units 23 to 32 from the
	// bottom. Its front devices go in bays 1 and 3 of 4, the rear one in bay 2 of 2, all half deep.
	for name, want := range map[string][3]int64{"front-a": {1, 4, 0}, "front-b": {3, 4, 0}, "rear-a": {2, 2, 1}} {
		v := dcimDevice(t, read, name)
		rear := v.Face == "rear"
		if *v.PositionU != 23 || *v.HeightU != 10 || v.Bay != want[0] || v.Bays != want[1] || rear != (want[2] == 1) || *v.FullDepth {
			t.Fatalf("%s: %s", name, asJSON(t, v))
		}
	}
	if v := dcimDevice(t, read, "chassis"); *v.HeightU != 0 || v.PositionU != nil || !noteOn(read, "device chassis (id 2)", "front and its rear slots") {
		t.Fatalf("%s", asJSON(t, v))
	}
	if v := dcimDevice(t, read, "wide-node"); v.Bays != 0 || v.PositionU != nil || !noteOn(read, "device wide (id 6)", "30 slots") {
		t.Fatalf("%s", asJSON(t, v))
	}
	if v := dcimDevice(t, read, "pdu-0"); *v.PDUAmps != 16 || v.PDUVolts != nil || !noteOn(read, "device pdu-0 (id 8)", "breaker of 0 poles") {
		t.Fatalf("%s", asJSON(t, v))
	}
	if v := dcimDevice(t, read, "pdu-x"); v.PDUVolts != nil || *v.PDUOutlets != 24 || !noteOn(read, "device pdu-x (id 9)", "no power panel") {
		t.Fatalf("%s", asJSON(t, v))
	}
}

// A connection is one cable, from whichever end it is read; a port in two connections and one to a
// device that is not carried over are problems, each said once.
func TestOpenDCIMConnections(t *testing.T) {
	read := odData(t, `{
		"DCs":[{"DataCenterID":1,"Name":"DC"}],
		"Devices":[{"DeviceID":1,"Label":"sw"},{"DeviceID":2,"Label":"x"},{"DeviceID":3,"Label":"y"},{"DeviceID":4,"Label":""},
			{"DeviceID":5,"Label":"dup"},{"DeviceID":6,"Label":"pdu","DeviceType":"CDU"},{"DeviceID":7,"Label":"srv"}],
		"Ports":{
			"1":[{"PortNumber":1,"Label":"Eth1","ConnectedDeviceID":2,"ConnectedPort":1},{"PortNumber":2,"Label":"Eth2","ConnectedDeviceID":4,"ConnectedPort":1}],
			"2":[{"PortNumber":1,"Label":"p1","ConnectedDeviceID":1,"ConnectedPort":1}],
			"3":[{"PortNumber":1,"Label":"p1","ConnectedDeviceID":2,"ConnectedPort":1}],
			"5":[{"PortNumber":1,"Label":"eth 1"},{"PortNumber":2,"Label":"Ethernet1","ConnectedDeviceID":1,"ConnectedPort":3}]},
		"PowerPorts":{
			"6":[{"PortNumber":3,"Label":"Power Connection 3","ConnectedDeviceID":7,"ConnectedPort":2}],
			"7":[{"PortNumber":2,"Label":"2","ConnectedDeviceID":6,"ConnectedPort":3,"Notes":"left feed"}]}}`).convert()
	cables := []string{}
	for _, k := range read.Document.Cables {
		cables = append(cables, k.A.Device+":"+k.A.Port+"-"+k.B.Device+":"+k.B.Port+"/"+k.Kind)
	}
	if want := []string{"sw:Eth1-x:p1/", "sw:Port 3-dup:Ethernet1 #2/", "srv:PSU2-pdu:3/power"}; !slices.Equal(cables, want) {
		t.Fatalf("%v", cables)
	}
	if want := []string{"device (id 4): invalid", "connection of device sw port Eth2 (id 1, port 2): not_found",
		"connection of device x port p1 (id 2, port 1): taken"}; !slices.Equal(problemKeys(read), want) {
		t.Fatalf("%v", problemKeys(read))
	}
	if !noteOn(read, "device dup (id 5)", "2 of its ports are named eth 1") {
		t.Fatalf("%s", asJSON(t, read.Notes))
	}
	if k := read.Document.Cables[2]; k.Description != "left feed" {
		t.Fatalf("%s", asJSON(t, k))
	}
}

// Racks stand where the drawing has them, turned as their fronts face, when every cabinet of the
// room is drawn; a room with one that is not has them in rows.
func TestOpenDCIMDrawing(t *testing.T) {
	read := odData(t, `{
		"DCs":[{"DataCenterID":1,"Name":"DC"},{"DataCenterID":2,"Name":"Half"}],
		"Zones":[{"ZoneID":1,"DataCenterID":2,"Description":"Z","MapX1":0,"MapY1":0,"MapX2":100,"MapY2":100}],
		"Cabinets":[{"CabinetID":1,"DataCenterID":1,"Location":"L","MapX1":100,"MapY1":100,"MapX2":160,"MapY2":130,"FrontEdge":"Left"},
			{"CabinetID":2,"DataCenterID":1,"Location":"R","MapX1":200,"MapY1":100,"MapX2":260,"MapY2":130,"FrontEdge":"Right"},
			{"CabinetID":3,"DataCenterID":1,"Location":"W","MapX1":300,"MapY1":100,"MapX2":340,"MapY2":160,"FrontEdge":""},
			{"CabinetID":4,"DataCenterID":2,"ZoneID":1,"Location":"In","MapX1":10,"MapY1":10,"MapX2":40,"MapY2":70},
			{"CabinetID":5,"DataCenterID":2,"ZoneID":1,"Location":"Off"}]}`).convert()
	// Widths along the fronts are 30, 30 and 40 pixels: the middle, 30, is 600 mm, 20 mm a pixel.
	// L faces left: drawn 60 wide by 30 deep, it is 600 wide and 1200 deep turned by 90, its middle
	// at 30,15 pixels from the corner, 1200 mm in.
	for name, want := range map[string][5]int64{"L": {1500, 900, 600, 1200, 90}, "R": {3500, 900, 600, 1200, 270}, "W": {5200, 1200, 800, 1200, 180}} {
		k := dcimRack(t, read, name)
		if got := [5]int64{*k.XMM, *k.YMM, k.WidthMM, k.DepthMM, *k.Rotation}; got != want {
			t.Fatalf("%s: %v", name, got)
		}
	}
	if !noteOn(read, "data center DC, room Main room", "20 mm to a pixel, a rack drawn 30 pixels wide being 600 mm") {
		t.Fatalf("%s", asJSON(t, read.Notes))
	}
	if k := dcimRack(t, read, "In"); k.XMM != nil || !noteOn(read, "zone Z (id 1)", "1 of its 2 cabinets are not on the drawing") {
		t.Fatalf("%s %s", asJSON(t, k), asJSON(t, read.Notes))
	}
}
