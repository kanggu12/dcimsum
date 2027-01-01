package importer

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/kanggu12/dcimsum/internal/model"
)

func listed(name string, set func(d *model.Device)) model.Device {
	d := model.Device{}
	d.Name, d.Kind, d.Status, d.HeightU, d.Face, d.SSHPort = name, "server", "active", 1, "front", 22
	set(&d)
	return d
}

// evil is a device whose texts are what someone would write to have them run, or to break a file.
func sheetDevices() []model.Device {
	room, u, watts := int64(3), int64(7), 412.5
	ip := "198.51.100.11"
	return []model.Device{
		listed("=HYPERLINK(\"http://x\")", func(d *model.Device) {
			d.Description = "-2+3 <b>&\x01 \"두 줄\"\n둘째 줄"
			d.AssetTag, d.RecordedSerial = "@SUM(A1)", "+82"
		}),
		listed("서버 01", func(d *model.Device) {
			d.HostIP, d.RoomID, d.PositionU = &ip, &room, &u
			d.SNMPEnabled = true
			d.RoomName, d.RackName, d.RoleName = "Hall A", "A01", "Compute"
			d.Tags = model.Tags{"gpu", "h100"}
			d.RecordedSerial = "00123"
			d.Observed.MemoryBytes, d.Observed.PowerWatts = 549755813888-40<<20, &watts
			d.DriftCount = 2
			d.Bays, d.Bay = 4, 2
			d.WeightKG = ptr(6.35)
		}),
		listed("pdu-a01-b", func(d *model.Device) { d.Kind, d.HeightU, d.StandSide = "pdu", 0, "right" }),
	}
}

// What a list is written as reads back as the same devices, in both forms, with a serial of
// digits still a serial.
func TestWriteDevicesReadsBack(t *testing.T) {
	for _, format := range []string{"csv", "xlsx"} {
		var b bytes.Buffer
		if err := WriteDevices(&b, format, sheetDevices(), map[int64]string{3: "North"}); err != nil {
			t.Fatal(err)
		}
		tab, err := ReadTable(context.Background(), "devices."+format, b.Bytes(), "")
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		m := GuessMapping(tab.Columns)
		for _, f := range TableFields {
			if _, ok := m[f.Name]; !ok {
				t.Errorf("%s: no column is taken for %s", format, f.Name)
			}
		}
		for field, col := range m {
			if tab.Columns[col] != field {
				t.Errorf("%s: %s is filled from %s", format, field, tab.Columns[col])
			}
		}
		d, problems := FromTable(tab, m, Place{})
		if len(problems) > 0 || len(d.Devices) != 3 {
			t.Fatalf("%s: %v %v", format, problems, d.Devices)
		}
		if p := d.Devices[2]; p.StandSide != "right" || !p.Has["stand_side"] || d.Devices[0].Has["stand_side"] {
			t.Errorf("%s: the side of an upright PDU: %+v", format, p)
		}
		a, c := d.Devices[0], d.Devices[1]
		if a.Name != "=HYPERLINK(\"http://x\")" || a.AssetTag != "@SUM(A1)" || a.Serial != "+82" || !strings.HasPrefix(a.Description, "-2+3 <b>&") || !strings.Contains(a.Description, "두 줄") {
			t.Errorf("%s: %+v", format, a)
		}
		if c.Name != "서버 01" || c.Site != "North" || c.Room != "Hall A" || c.Rack != "A01" || *c.PositionU != 7 || c.Bays != 4 || c.Bay != 2 || c.WeightKG == nil || *c.WeightKG != 6.35 || a.Has["weight_kg"] || c.Serial != "00123" || len(c.Tags) != 2 || c.HostIP != "198.51.100.11" ||
			c.SNMPEnabled == nil || !*c.SNMPEnabled || c.Has["snmp_address"] || a.SNMPEnabled != nil {
			t.Errorf("%s: %+v", format, c)
		}
	}
}

// No cell of a CSV file starts with what a spreadsheet takes for a formula.
func TestWriteDevicesGuardsFormulas(t *testing.T) {
	var b bytes.Buffer
	if err := WriteDevices(&b, "csv", sheetDevices(), nil); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.HasPrefix(out, "\ufeffname,kind,") {
		t.Errorf("starts with %q", out[:20])
	}
	for _, want := range []string{`"'=HYPERLINK(""http://x"")"`, "'@SUM(A1)", "'+82", `"'-2+3 <b>`, ",412.5,", ",512,"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
	for _, s := range []string{"=1", "+1", "-1", "@x", "\tx", "\r=1", "plain", "'quoted", "", "'-1", "'=a", "''+x", "'", "''", "x;=1", "x; =1", "x;'=1", "a;b", "=1;=2"} {
		if got := unguard(guard(s)); got != s {
			t.Errorf("%q came back as %q", s, got)
		}
	}
}

// A workbook writes some characters by their number (_x0041_): a name that looks like one comes back
// as it was.
func TestXLSXKeepsNamesThatLookNumbered(t *testing.T) {
	for _, s := range []string{"rack_x0041_b", "_x005F_", "_x005f_x0041_", "a_x00", "_xZZZZ_", "_x0041", "__x0041__"} {
		if got := unescapeX(xlsxText(s)); got != s {
			t.Errorf("%q came back as %q", s, got)
		}
	}
}

// Another program's reader opens the workbook: text that looks like a formula is text, numbers are
// numbers, and the names stay in sight with the filter on.
func TestWriteXLSXOpensElsewhere(t *testing.T) {
	var b bytes.Buffer
	if err := WriteDevices(&b, "xlsx", sheetDevices(), nil); err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(&b)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	get := func(cell string) string {
		v, err := f.GetCellValue("Devices", cell)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	if get("A1") != "name" || get("A2") != `=HYPERLINK("http://x")` || get("A3") != "서버 01" {
		t.Errorf("%q %q %q", get("A1"), get("A2"), get("A3"))
	}
	if formula, _ := f.GetCellFormula("Devices", "A2"); formula != "" {
		t.Errorf("a name became the formula %q", formula)
	}
	if kind, _ := f.GetCellType("Devices", "I3"); get("I3") != "7" || kind == excelize.CellTypeInlineString {
		t.Errorf("the unit is %q of type %v", get("I3"), kind)
	}
	if p, err := f.GetPanes("Devices"); err != nil || !p.Freeze && p.YSplit != 1 {
		t.Errorf("panes %+v %v", p, err)
	}
}

// How dependable the devices were is a workbook with a sheet for each part of it, and a sheet alone when one is asked for.
func TestReliabilityBookOpensElsewhere(t *testing.T) {
	share, to := 99.95, model.Millis(1_790_000_600_000)
	r := &model.Reliability{All: model.ReliabilityNumbers{Devices: 2, Availability: &share, Target: 99.9, Repair: &model.Lasted{Count: 1, MeanS: 600, MedianS: 600, P90S: 600}},
		Places:  []model.ReliabilityPlace{{Kind: "room", Name: "=Hall", SiteName: "Main"}},
		Months:  []model.ReliabilityMonth{{Month: "2026-08"}, {Month: "2026-09"}},
		Devices: []model.ReliabilityDevice{{Name: "gpu01", Kind: "server", DownS: 600}},
		Outages: []model.ReliabilityOutage{{Device: "gpu01", Code: "ssh", From: 1_790_000_000_000, To: &to, Seconds: 600}}}
	open := func(sheet string) *excelize.File {
		t.Helper()
		var b bytes.Buffer
		if err := WriteReliability(&b, "xlsx", sheet, r, time.UTC); err != nil {
			t.Fatal(err)
		}
		f, err := excelize.OpenReader(&b)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	f := open("")
	if got := f.GetSheetList(); !slices.Equal(got, []string{"Places", "Months", "Devices", "Outages"}) {
		t.Fatalf("%v", got)
	}
	for at, want := range map[[2]string]string{{"Places", "A2"}: "all", {"Places", "C3"}: "=Hall", {"Places", "E2"}: "99.95", {"Months", "A3"}: "2026-09", {"Devices", "A2"}: "gpu01", {"Outages", "E2"}: "2026-09-21 14:13:20", {"Outages", "G2"}: "10"} {
		if got, err := f.GetCellValue(at[0], at[1]); err != nil || got != want {
			t.Errorf("%v: %q %v, want %q", at, got, err, want)
		}
	}
	if got := open("outages").GetSheetList(); !slices.Equal(got, []string{"Outages"}) {
		t.Errorf("%v", got)
	}
}

func TestHostFiles(t *testing.T) {
	ip := func(s string) *string { return &s }
	path := int64(4)
	unit := int64(12)
	devs := []model.Device{
		listed("gpu 01", func(d *model.Device) {
			d.HostIP, d.SSHPort, d.AccessPathID, d.PositionU = ip("198.51.100.11"), 2222, &path, &unit
			d.RoleName, d.RoomName, d.RackName, d.Tags = "GPU node", "서버룸 1", "A01", model.Tags{"h100", "H100"}
		}),
		listed("gpu-01", func(d *model.Device) { d.HostIP = ip("2001:db8::7") }),
		listed("no-address", func(d *model.Device) {}),
		// Nothing in a name ends its line or starts another entry.
		listed("*\nHost all", func(d *model.Device) { d.HostIP = ip("198.51.100.13") }),
	}
	paths := map[int64]*model.AccessPath{4: {AccessPathInput: model.AccessPathInput{Name: "jump", Hops: []model.Hop{{Host: "jump.example.net", Port: 22}, {Host: "2001:db8::1", Port: 2200}}}}}
	now := time.Date(2026, 12, 19, 3, 4, 0, 0, time.UTC)
	var b bytes.Buffer
	if err := WriteSSHConfig(&b, devs, paths, now); err != nil {
		t.Fatal(err)
	}
	want := `# Written by dcimsum, 2026-12-19 03:04 UTC. Name it in an Include line of ~/.ssh/config.

Host gpu-01
  HostName 198.51.100.11
  Port 2222
  ProxyJump jump.example.net,[2001:db8::1]:2200

Host gpu-01-2
  HostName 2001:db8::7

Host Host-all
  HostName 198.51.100.13
`
	if b.String() != want {
		t.Errorf("ssh_config:\n%s", b.String())
	}

	b.Reset()
	if err := WriteAnsible(&b, devs[:2], paths, now); err != nil {
		t.Fatal(err)
	}
	want = `# Written by dcimsum, 2026-12-19 03:04 UTC.
all:
  hosts:
    "gpu-01":
      ansible_host: "198.51.100.11"
      ansible_port: 2222
      ansible_ssh_common_args: "-o ProxyJump=jump.example.net,[2001:db8::1]:2200"
      dcimsum_name: !unsafe "gpu 01"
      dcimsum_room: !unsafe "서버룸 1"
      dcimsum_rack: !unsafe "A01"
      dcimsum_unit: 12
    "gpu-01-2":
      ansible_host: "2001:db8::7"
      dcimsum_name: !unsafe "gpu-01"
  children:
    kind_server:
      hosts:
        "gpu-01":
        "gpu-01-2":
    rack_서버룸_1_a01:
      hosts:
        "gpu-01":
    role_gpu_node:
      hosts:
        "gpu-01":
    room_서버룸_1:
      hosts:
        "gpu-01":
    status_active:
      hosts:
        "gpu-01":
        "gpu-01-2":
    tag_h100:
      hosts:
        "gpu-01":
`
	if b.String() != want {
		t.Errorf("inventory:\n%s", b.String())
	}
	b.Reset()
	if err := WriteAnsible(&b, nil, nil, now); err != nil || !strings.HasSuffix(b.String(), "all:\n  hosts: {}\n") {
		t.Errorf("no device: %q %v", b.String(), err)
	}
	// A jump host whose name could say something else to ssh is not written.
	if j := jumps(&model.AccessPath{AccessPathInput: model.AccessPathInput{Hops: []model.Hop{{Host: "a b", Port: 22}}}}); j != "" {
		t.Errorf("jumps %q", j)
	}
}

// An address or a jump host that holds more than an address writes nothing into the files, also
// when the database has one from before they were checked, and nothing in them is a template.
func TestHostFilesOfUnsafeAddresses(t *testing.T) {
	ip := func(s string) *string { return &s }
	path := int64(4)
	devs := []model.Device{
		listed("zone", func(d *model.Device) { d.HostIP = ip("fe80::1%eth0\nMatch exec \"touch /tmp/x\"") }),
		listed("hop", func(d *model.Device) { d.HostIP, d.AccessPathID = ip("198.51.100.11"), &path }),
		listed("{{ lookup('pipe', 'id') }}", func(d *model.Device) { d.HostIP = ip("198.51.100.12") }),
	}
	paths := map[int64]*model.AccessPath{4: {AccessPathInput: model.AccessPathInput{Hops: []model.Hop{{Host: "fe80::1%x -o ProxyCommand=id"}}}}}
	var ssh, ansible bytes.Buffer
	if err := WriteSSHConfig(&ssh, devs, paths, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := WriteAnsible(&ansible, devs, paths, time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]string{"ssh_config": ssh.String(), "inventory": ansible.String()} {
		if strings.Contains(s, "Match") || strings.Contains(s, "Proxy") || !strings.Contains(s, "198.51.100.11") {
			t.Errorf("%s:\n%s", name, s)
		}
	}
	if !strings.Contains(ansible.String(), `dcimsum_name: !unsafe "{{ lookup`) {
		t.Errorf("a name is a template:\n%s", &ansible)
	}
}

// Many devices of one name are numbered in a time that grows with them, not with their square.
func TestHostFilesOfOneName(t *testing.T) {
	a := "198.51.100.11"
	devs := make([]model.Device, 50000)
	for i := range devs {
		devs[i] = listed("node", func(d *model.Device) { d.HostIP = &a })
	}
	start := time.Now()
	list := hosts(devs)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %s", d)
	}
	if len(list) != len(devs) || list[2].alias != "node-3" || list[49999].alias != "node-50000" {
		t.Errorf("%d names, the third %s", len(list), list[2].alias)
	}
}
