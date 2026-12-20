package parse

import (
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
)

// raidRun parses sections of the RAID tools, checked against the catalog.
func raidRun(t *testing.T, name string, ss ...sec) *collect.Result {
	t.Helper()
	res := Parse(build("root", true, ss...))
	checkContract(t, name, res)
	return res
}

// cell checks some columns of the row of a table with a name.
func cell(t *testing.T, res *collect.Result, key, name string, want map[string]any) {
	t.Helper()
	r := find(rows(t, res, key), "name", name)
	if r == nil {
		t.Errorf("%s: no %s in %v", key, name, rows(t, res, key))
		return
	}
	for k, v := range want {
		if r[k] != v {
			t.Errorf("%s %s: %s = %#v, want %#v", key, name, k, r[k], v)
		}
	}
}

// TestStorCLI reads a controller with a RAID 6 of four SSDs, with the details of two of them.
func TestStorCLI(t *testing.T) {
	res := raidRun(t, "ep420i", fileSec(t, "storcli", "raid/storcli-ep420i.json"), fileSec(t, "storcli-disks", "raid/storcli-ep420i-disks.json"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_controllers", "c0", map[string]any{"health": "ok", "battery": "ok", "model": "PRAID EP420i", "serial": "0000000000000001",
		"firmware": "24.21.0-0076", "pci_slot": "0000:02:00.0", "temperature_c": int64(52)})
	cell(t, res, "storage.raid_arrays", "c0/v0", map[string]any{"state": "ok", "level": "raid6"})
	if n := len(rows(t, res, "storage.raid_disks")); n != 4 {
		t.Errorf("%d disks, want 4", n)
	}
	cell(t, res, "storage.raid_disks", "c0/252:0", map[string]any{"health": "ok", "state": "online", "array": "c0/v0", "serial": "EX2656001",
		"model": "Micron_5200_MTFDDAK960TDC", "media": "ssd", "protocol": "SATA", "temperature_c": int64(21), "media_errors": int64(0)})
	// 893.750 GB of the tool are 1024 MB each: the disk is sold as 960 GB.
	if b := find(rows(t, res, "storage.raid_disks"), "name", "c0/252:0")["size_bytes"].(int64); b/1e9 != 959 {
		t.Errorf("size %d", b)
	}

	// The newer controller, with what /cALL/vALL adds: the disks of each array and its name in the
	// operating system. Its SAS disks pad their serials with spaces.
	res = raidRun(t, "9560", fileSec(t, "storcli", "raid/storcli-9560.json"), fileSec(t, "storcli-arrays", "raid/storcli-9560-arrays.json"),
		fileSec(t, "storcli-disks", "raid/storcli-9560-disks.json"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_arrays", "c0/v237", map[string]any{"state": "ok", "level": "raid0", "device": "sdj", "disks": int64(1)})
	cell(t, res, "storage.raid_disks", "c0/251:3", map[string]any{"array": "c0/v237", "serial": "EXST180003", "media": "hdd", "protocol": "SAS", "temperature_c": int64(32)})
}

// TestStorCLIFaults: a disk gone bad, an array short of a disk, one being put right, and a battery
// that failed.
func TestStorCLIFaults(t *testing.T) {
	res := raidRun(t, "3108", fileSec(t, "perccli", "raid/storcli-3108-diskbad.json"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_disks", "c0/252:1", map[string]any{"health": "critical", "state": "failed", "array": "c0/v0"})
	cell(t, res, "storage.raid_controllers", "c0", map[string]any{"battery": "", "model": "AVAGO 3108 MegaRAID"})

	// The words for the states that the captures do not show, put in their place.
	in := string(fixture(t, "raid/storcli-ep420i.json"))
	change := func(s, from, to string, n int) string {
		if strings.Count(s, from) < n {
			t.Fatalf("no %q to change", from)
		}
		return strings.Replace(s, from, to, n)
	}
	vd := strings.Index(in, `"VD LIST"`)
	for state, want := range map[string]string{"Pdgd": "degraded", "Dgrd": "degraded", "OfLn": "failed", "Offline": "failed", "Rec": "rebuilding", "Optl": "ok"} {
		s := in[:vd] + change(in[vd:], `"State" : "Optl"`, `"State" : "`+state+`"`, 1)
		cell(t, raidRun(t, state, sec{"storcli", "0", s}, sec{"raid", "0", ""}), "storage.raid_arrays", "c0/v0", map[string]any{"state": want})
	}
	bat := strings.Index(in, `"Cachevault_Info"`)
	for state, want := range map[string]string{"Failed": "failed", "Degraded": "degraded", "Dgd (Needs Attention)": "degraded", "Optimal": "ok", "Learning": "charging"} {
		s := in[:bat] + change(in[bat:], `"State" : "Optimal"`, `"State" : "`+state+`"`, 1)
		cell(t, raidRun(t, state, sec{"storcli", "0", s}, sec{"raid", "0", ""}), "storage.raid_controllers", "c0", map[string]any{"battery": want})
	}

	// A disk that is being rebuilt into an array makes it a rebuilding one, with how far it is.
	pd := strings.Index(in, `"PD LIST"`)
	s := in[:vd] + change(in[vd:pd], `"State" : "Optl"`, `"State" : "Pdgd"`, 1) + strings.Replace(in[pd:], `"EID:Slt" : "252:1",`+"\n\t\t\t\t\t\t\"DID\" : 3,\n\t\t\t\t\t\t\"State\" : \"Onln\"", `"EID:Slt" : "252:1",`+"\n\t\t\t\t\t\t\"DID\" : 3,\n\t\t\t\t\t\t\"State\" : \"Rbld\"", 1)
	res = raidRun(t, "rebuild", sec{"storcli", "0", s}, fileSec(t, "storcli-rebuild", "raid/storcli-rebuild.json"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_disks", "c0/252:1", map[string]any{"state": "rebuilding", "health": "ok"})
	cell(t, res, "storage.raid_arrays", "c0/v0", map[string]any{"state": "rebuilding", "rebuild_percent": 37.0})

	// A disk that says it will fail is one to look at, though the controller still uses it.
	d := change(string(fixture(t, "raid/storcli-ep420i-disks.json")), `"S.M.A.R.T alert flagged by drive" : "No"`, `"S.M.A.R.T alert flagged by drive" : "Yes"`, 1)
	res = raidRun(t, "smart", sec{"storcli", "0", in}, sec{"storcli-disks", "0", d}, sec{"raid", "0", ""})
	cell(t, res, "storage.raid_disks", "c0/252:0", map[string]any{"health": "warning", "state": "online"})
}

// TestStorCLIPassThrough: a controller without RAID lists its disks as unused, and those the operating
// system has are in use all the same. A disk wired to the controller directly has no enclosure.
func TestStorCLIPassThrough(t *testing.T) {
	in := strings.Replace(string(fixture(t, "raid/storcli-hba.json")), `"EID:Slt" : "12:1"`, `"EID:Slt" : " :1"`, 1)
	details := `{"Controllers":[{"Command Status":{"Controller":0,"Status":"Success"},"Response Data":{
		"Drive /c0/s1":[{"EID:Slt":" :1","DID":1,"State":"UGood","DG":"-","Size":"7.277 TB","Intf":"SATA","Med":"HDD","Model":"HGST HUS728T8TALE6L4"}],
		"Drive /c0/s1 - Detailed Information":{"Drive /c0/s1 State":{"Media Error Count":3},"Drive /c0/s1 Device attributes":{"SN":"EXHDD0009"}}}}]}`
	lsblk := `{"blockdevices":[{"name":"sdq","type":"disk","size":8001563222016,"serial":"EXHDD0009"}]}`
	res := raidRun(t, "hba", sec{"storcli", "0", in}, sec{"storcli-disks-direct", "0", details}, sec{"lsblk", "0", lsblk}, sec{"raid", "0", ""})
	cell(t, res, "storage.raid_controllers", "c0", map[string]any{"model": "LSI3008-IT", "serial": "EX3008001", "firmware": "00.00.00.00", "pci_slot": "0000:3d:00.0", "battery": ""})
	cell(t, res, "storage.raid_disks", "c0/1", map[string]any{"state": "jbod", "serial": "EXHDD0009", "media_errors": int64(3), "array": ""})
	cell(t, res, "storage.raid_disks", "c0/12:0", map[string]any{"state": "unused"})
	if a := rows(t, res, "storage.raid_arrays"); len(a) != 0 {
		t.Errorf("arrays %v", a)
	}
}

// TestSSACLI reads an HPE controller of Gen10 with two arrays and a disk that is in none.
func TestSSACLI(t *testing.T) {
	res := raidRun(t, "p816i", fileSec(t, "ssacli", "raid/ssacli-p816i.txt"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_controllers", "slot0", map[string]any{"health": "ok", "battery": "ok", "model": "HPE Smart Array P816i-a SR Gen10", "serial": "EXHPE0001",
		"firmware": "5.00", "pci_slot": "0000:5c:00.0", "temperature_c": int64(64)})
	if n := len(rows(t, res, "storage.raid_arrays")); n != 2 {
		t.Errorf("%d arrays, want 2", n)
	}
	cell(t, res, "storage.raid_arrays", "slot0/ld1", map[string]any{"state": "ok", "level": "raid1", "label": "OS Drive", "device": "sdc", "disks": int64(2)})
	cell(t, res, "storage.raid_disks", "slot0/4I:6:1", map[string]any{"state": "online", "health": "ok", "array": "slot0/ld1", "media": "ssd", "protocol": "SAS",
		"model": "HPE MO000800JXBEV", "size_bytes": int64(800e9), "temperature_c": int64(51)})
	cell(t, res, "storage.raid_disks", "slot0/1I:1:1", map[string]any{"state": "unused", "array": "", "media": "hdd"})
}

// TestSSACLIFaults: what its words for a fault become.
func TestSSACLIFaults(t *testing.T) {
	res := raidRun(t, "faults", fileSec(t, "ssacli", "raid/ssacli-faults.txt"), sec{"raid", "0", ""})
	cell(t, res, "storage.raid_controllers", "slot0", map[string]any{"health": "ok", "battery": "failed"})
	cell(t, res, "storage.raid_arrays", "slot0/ld1", map[string]any{"state": "degraded", "level": "raid1", "disks": int64(2)})
	cell(t, res, "storage.raid_arrays", "slot0/ld2", map[string]any{"state": "rebuilding", "rebuild_percent": 23.0, "disks": int64(3)})
	for name, want := range map[string]map[string]any{
		"slot0/1I:1:2": {"health": "critical", "state": "failed", "array": "slot0/ld1"},
		"slot0/1I:1:4": {"health": "ok", "state": "rebuilding", "array": "slot0/ld2"},
		"slot0/1I:1:5": {"health": "warning", "state": "online"},
		"slot0/1I:1:6": {"health": "ok", "state": "spare", "array": "slot0/ld2"},
		"slot0/1I:1:7": {"state": "unused", "array": ""},
	} {
		cell(t, res, "storage.raid_disks", name, want)
	}
}

// TestRAIDMissing: a machine with no such controller has none, one whose tool is not there says so,
// and an answer that was cut off keeps what was seen before.
func TestRAIDMissing(t *testing.T) {
	lspci := func(class, vendor string) sec {
		return sec{"lspci", "0", "Slot:\t0000:02:00.0\nClass:\tRAID bus controller [" + class + "]\nVendor:\tMaker [" + vendor + "]\nDevice:\tCard [005d]\n"}
	}
	for name, c := range map[string]struct {
		ss   []sec
		want string
	}{
		"no such controller":    {[]sec{lspci("0106", "8086"), {"raid", "absent", ""}}, ""},
		"chipset RAID":          {[]sec{lspci("0104", "8086"), {"raid", "absent", ""}}, ""},
		"no tool":               {[]sec{lspci("0104", "1000"), {"raid", "absent", ""}}, NotInstalled},
		"no root":               {[]sec{lspci("0104", "1000"), {"raid", "noroot", ""}}, NeedsRoot},
		"no root, no card":      {[]sec{lspci("0106", "8086"), {"raid", "noroot", ""}}, ""},
		"tool without any card": {[]sec{lspci("0106", "8086"), {"storcli", "1", `{"Controllers":[{"Command Status":{"Status":"Failure","Description":"No Controller found"}}]}`}, {"raid", "0", ""}}, ""},
	} {
		res := raidRun(t, name, c.ss...)
		if got := res.Missing["storage.raid_arrays"]; got != c.want || res.Partial {
			t.Errorf("%s: missing %q, want %q (partial %v)", name, got, c.want, res.Partial)
		}
		if l, ok := res.Facts["storage.raid_disks"].([]any); (c.want == "") != (ok && len(l) == 0) {
			t.Errorf("%s: disks %v", name, res.Facts["storage.raid_disks"])
		}
	}
	res := raidRun(t, "cut", lspci("0104", "1000"), sec{"storcli", "cut", `{"Controllers":[{"Command Sta`}, sec{"raid", "0", ""})
	if !res.Partial || res.Missing["storage.raid_disks"] != Failed {
		t.Errorf("a cut answer: partial %v, missing %q", res.Partial, res.Missing["storage.raid_disks"])
	}
	// One of two controllers that does not answer leaves what the other says.
	both := strings.Replace(string(fixture(t, "raid/storcli-ep420i.json")), `"Controllers" : [`, `"Controllers" : [ {"Command Status" : {"Controller" : 1, "Status" : "Failure", "Description" : "Controller 1 not found"}},`, 1)
	res = raidRun(t, "one of two", sec{"storcli", "3", both}, sec{"raid", "0", ""})
	if c := rows(t, res, "storage.raid_controllers"); len(c) != 1 {
		t.Errorf("controllers %v", c)
	}
}
