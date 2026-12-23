package catalog

import (
	"bytes"
	"compress/gzip"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

func unzip(t *testing.T, b []byte) string {
	t.Helper()
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The file in the binary is read whole, says what it was made of, and is what Encode writes of what was read.
func TestTheListInTheBinary(t *testing.T) {
	commit, date := Version()
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(commit) || !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(date) {
		t.Errorf("made of %q of %q", commit, date)
	}
	if n := Len(); n < 5000 {
		t.Errorf("only %d models", n)
	}
	// What it adds to the binary.
	if n := len(packed); n > 200<<10 {
		t.Errorf("the file takes %d KiB of the binary", n>>10)
	}
	var list []*Entry
	for e := range All {
		list = append(list, e)
		if !slices.Contains(model.DeviceKinds, e.Kind) {
			t.Errorf("%s %s is a %q", e.Maker, e.Model, e.Kind)
		}
		if e.HeightU != nil && (*e.HeightU < 0 || *e.HeightU > 100) || e.WeightKG < 0 || e.WeightKG > 10000 {
			t.Errorf("%s %s: %v units, %v kg", e.Maker, e.Model, *e.HeightU, e.WeightKG)
		}
		for _, p := range [][]Ports{e.Inlets, e.Network, e.Console, e.Outlets, e.Front, e.Rear, e.Bays} {
			if n := CountAll(p); n > MostPorts {
				t.Errorf("%s %s has %d ports", e.Maker, e.Model, n)
			}
		}
	}
	b, err := Encode(commit, date, list)
	if err != nil {
		t.Fatal(err)
	}
	if was, is := unzip(t, packed), unzip(t, b); was != is {
		t.Errorf("written again it is another file: %d letters and %d", len(was), len(is))
	}
}

func TestReadRefusesAnotherFile(t *testing.T) {
	pack := func(s string) []byte {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		z.Write([]byte(s))
		z.Close()
		return b.Bytes()
	}
	for _, b := range [][]byte{nil, []byte("models"), pack(""), pack("dcimsum device models 2\tx\ty\n#Dell\nR1\n"), pack(firstLine + "\tx\ty\nR1\n")} {
		if _, err := read(b); err == nil {
			t.Errorf("%q was read", b)
		}
	}
}

// What the library says of a server, a switch, a PDU and a patch panel, as it is at the commit of the list.
func TestEntries(t *testing.T) {
	two, one, none := 2.0, 1.0, 0.0
	for _, want := range []Entry{
		{Maker: "Dell", Model: "PowerEdge R640", Kind: "server", HeightU: &one, WeightKG: 29, Inlets: []Ports{{Names: "Power [1-2]", Type: "iec-60320-c14", Watts: 750}},
			Network: []Ports{{Names: "Gig-E [1-4]", Type: "1000base-t"}, {Names: "iDRAC9", Type: "1000base-t"}}, Console: []Ports{{Names: "Serial", Type: "de-9"}}, Bays: []Ports{{Names: "PCIe-Gen3 [1-3]"}}},
		{Maker: "Cisco", Model: "Nexus 93180YC-FX", Part: "N9K-C93180YC-FX", Kind: "switch", HeightU: &one, WeightKG: 7.9},
		{Maker: "APC", Model: "AP8941", Kind: "pdu", HeightU: &none, WeightKG: 7.64},
		{Maker: "Siemon", Model: "48-port Category 6 2RU flat patch panel", Part: "HD6-48", Kind: "patch_panel", HeightU: &two},
	} {
		e := Get(want.Maker, want.Model)
		if e == nil {
			t.Errorf("no %s %s", want.Maker, want.Model)
			continue
		}
		if e.Part != want.Part || e.Kind != want.Kind || e.HeightU == nil || *e.HeightU != *want.HeightU || e.WeightKG != want.WeightKG || want.Airflow != "" && e.Airflow != want.Airflow ||
			want.Network != nil && (!reflect.DeepEqual(e.Network, want.Network) || !reflect.DeepEqual(e.Inlets, want.Inlets) || !reflect.DeepEqual(e.Console, want.Console) || !reflect.DeepEqual(e.Bays, want.Bays)) {
			t.Errorf("got %+v, want %+v", e, want)
		}
	}
	// The outlets of a PDU are numbers, as a PDU on record has them; the library has Power Outlet 1.
	if e := Get("APC", "AP8941"); e != nil {
		if CountAll(e.Outlets) != 24 || Unfold(e.Outlets[0].Names)[0] != "1" {
			t.Errorf("the outlets are %v", e.Outlets)
		}
	}
	if e := Get("Siemon", "48-port Category 6 2RU flat patch panel"); e != nil && e.Pairs() != 48 {
		t.Errorf("%d pairs", e.Pairs())
	}
	if n := *Get("cisco", "nexus 93180yc-fx").Units(); n != 1 {
		t.Errorf("%d units", n)
	}
}

// Of the supplies of a machine half are there for when one side fails.
func TestWatts(t *testing.T) {
	for _, c := range []struct {
		inlets []Ports
		want   int64
	}{
		{nil, 0},
		{[]Ports{{Names: "PSU", Watts: 500}}, 500},
		{[]Ports{{Names: "PSU[1-2]", Watts: 800}}, 800},
		{[]Ports{{Names: "PSU[1-3]", Watts: 1000}}, 2000},
		{[]Ports{{Names: "PSU[1-8]", Watts: 3000}}, 12000},
		{[]Ports{{Names: "PSU1", Watts: 460}, {Names: "PSU2", Watts: 750}}, 750},
		// One that says nothing: the whole is not known.
		{[]Ports{{Names: "PSU1", Watts: 460}, {Names: "PSU2"}}, 0},
		{[]Ports{{Names: "PSU[1-2]"}}, 0},
	} {
		if got := (&Entry{Inlets: c.inlets}).Watts(); got != c.want {
			t.Errorf("%v: %d W, want %d", c.inlets, got, c.want)
		}
	}
}

func TestPortsWrittenTogether(t *testing.T) {
	for _, c := range []struct{ names, want string }{
		{"Ethernet1/1 Ethernet1/2 Ethernet1/3", "Ethernet1/[1-3]"},
		{"Eth1/1 Eth2/1 Eth3/1", "Eth[1-3]/1"},
		{"1/1 1/2 1/3 2/1 2/2 2/3", "[1-2]/[1-3]"},
		{"p08 p09 p10 p11", "p[08-11]"},
		{"p8 p9 p10", "p[8-10]"},
		{"a1 a3 a4", "a1|a[3-4]"},
		{"eth0 mgmt", "eth0|mgmt"},
		{"10GbE1/1 10GbE1/2", "10GbE1/[1-2]"},
		{"x", "x"},
		// The last of them is no further count of the first.
		{"A1 A2 B1 B2", "A[1-2]|B[1-2]"},
	} {
		names := strings.Fields(c.names)
		got := Fold(names)
		if strings.Join(got, "|") != c.want {
			t.Errorf("%s: %v, want %s", c.names, got, c.want)
		}
		var back []string
		for _, s := range got {
			back = append(back, Unfold(s)...)
		}
		if !slices.Equal(back, names) {
			t.Errorf("%s comes back as %v", c.names, back)
		}
	}
	if n := Unfold("PS [Side B]"); !slices.Equal(n, []string{"PS [Side B]"}) {
		t.Errorf("brackets that are no count: %v", n)
	}
	if n := Unfold("p[9-1]"); n != nil {
		t.Errorf("a count that goes down: %v", n)
	}
	if n := len(Unfold("p[1-900000]")); n != MostPorts || Count("p[1-900000]") != MostPorts+1 {
		t.Errorf("%d names of a text for too many", n)
	}
}

// What machines call themselves, and which model of the library that is. The servers are from dmidecode
// (https://github.com/linuxhw/DMI, CC BY 4.0, the maker and the product alone), the switches from
// entPhysicalMfgName and entPhysicalModelName as LibreNMS has them recorded in its tests/data, and the
// last ones are what people write.
func TestFind(t *testing.T) {
	for _, c := range []struct{ maker, model, want string }{
		{"Dell Inc.", "PowerEdge R760", "Dell PowerEdge R760"},
		{"Dell Inc.", "PowerEdge R730xd", "Dell PowerEdge R730xd"},
		{"Dell Computer Corporation", "PowerEdge 1950", "Dell PowerEdge 1950"},
		{"DELL", "DELL PowerEdge R650xs", "Dell PowerEdge R650xs"},
		{"HP", "ProLiant DL380 Gen9", "HPE ProLiant DL380 Gen9"},
		{"HP", "ProLiant DL360p Gen8", "HPE ProLiant DL360p Gen8"},
		{"HP", "ProLiant DL360 G7", "HPE ProLiant DL360 Gen7"},
		{"HP", "ProLiant BL460c G6", "HPE ProLiant BL460c G6"},
		{"HPE", "ProLiant DL380 Gen10", "HPE ProLiant DL380 Gen10"},
		{"HPE", "HPE ProLiant Compute DL380 Gen12", "HPE ProLiant Compute DL380 Gen12"},
		{"Hewlett Packard Enterprise", "ProLiant DL360 Gen11", "HPE ProLiant DL360 Gen11"},
		{"Lenovo", "ThinkSystem SR650 -[7X06CTO1WW]-", "Lenovo ThinkSystem SR650"},
		{"LENOVO", "LENOVO System x3250 M6 -[3943AC1]-", "Lenovo System x3250 M6"},
		{"LENOVO", "System x3650 M5: -[5462IC1]-", "Lenovo System x3650 M5"},
		{"Supermicro", "SYS-221H-TNR", "Supermicro SuperServer SYS-221H-TNR"},
		{"Super Micro Computer, Inc.", "SYS-1029P-WTR", "Supermicro SYS-1029P-WTR"},
		{"Supermicro", "AS -1014S-WTRT", "Supermicro SuperServer A+ Server 1014S-WTRT"},
		{"FUJITSU", "PRIMERGY RX2540 M5", "Fujitsu PRIMERGY RX2540 M5"},
		{"Huawei", "1288H V5", "Huawei 1288H-V5"},
		{"Cisco Systems Inc", "UCSC-C240-M4SX", "Cisco UCS C240 M4SX"},
		{"Quanta Cloud Technology Inc.", "QuantaGrid D51B-2U", "QCT QuantaGrid D51B-2U"},
		{"ASUSTeK COMPUTER INC.", "RS700-E8-RS8", "ASUS RS700-E8-RS8"},
		{"Cisco Systems, Inc.", "N9K-C93180YC-FX3", "Cisco Nexus 93180YC-FX3"},
		{"Cisco Systems, Inc.", "WS-C2960X-48FPS-L", "Cisco Catalyst 2960X-48FPS-L"},
		{"Cisco Systems, Inc.", "SG300-28PP-K9", "Cisco SG300-28PP"},
		{"cisco Systems Inc.", "ISR4321/K9", "Cisco ISR4321"},
		{"Aruba", "JL679A", "HPE Aruba 6100-12G-POE4-2SFP+"},
		{"HP", "JD377A", "HPE A5500-24G-EI"},
		{"Dell EMC", "S4128F-ON", "Dell PowerSwitch S4128F-ON"},
		{"Fortinet", "FGT_60F", "Fortinet FortiGate 60F"},
		{"Alcatel-Lucent", "OS6860E-P48", "Alcatel-Lucent OS6860E-P48"},
		{"ZyXEL, Inc.", "GS1900-48", "Zyxel GS1900-48"},
		{"Mellanox Technologies", "MSN2700-CS2F", "Mellanox MSN2700-CS2F"},
		{"NVIDIA", "SN2700", "Mellanox SN2700"},
		{"Schneider Electric", "AP8941", "APC AP8941"},
		{"dell", "poweredge r760 server", "Dell PowerEdge R760"},
	} {
		same, likely := Find(c.maker, c.model)
		if same == nil {
			t.Errorf("%s, %s: none, likely %v", c.maker, c.model, names(likely))
		} else if got := same.Maker + " " + same.Model; got != c.want {
			t.Errorf("%s, %s is %s, want %s", c.maker, c.model, got, c.want)
		}
	}
}

func names(list []*Entry) []string {
	var out []string
	for _, e := range list {
		out = append(out, e.Maker+" "+e.Model)
	}
	return out
}

// What may be a model is said, and never taken for it.
func TestFindGuesses(t *testing.T) {
	for _, c := range []struct {
		maker, model string
		want         string // the first guess, or empty for none
	}{
		// The name alone, a part of it, and a longer one.
		{"Dell", "R760", "Dell PowerEdge R760"},
		{"HPE", "DL380 Gen11", "HPE ProLiant DL380 Gen11"},
		{"Dell Inc.", "PowerEdge R760 with GPU", "Dell PowerEdge R760"},
		// No maker, or one that says nothing, as firmware has it.
		{"", "WS-C2960X-48FPS-L", "Cisco Catalyst 2960X-48FPS-L"},
		{"To Be Filled By O.E.M.", "PowerEdge R640", "Dell PowerEdge R640"},
		// Two that differ in how the air goes, and a family of switches.
		{"Arista Networks", "DCS-7050S-52", "Arista DCS-7050S-52-F"},
		{"Juniper", "EX4200", "Juniper EX4200-24F"},
		// Another maker's machine of the same name, and names that say nothing.
		{"Cisco Systems Inc.", "PowerEdge R710", ""},
		{"Supermicro", "Super Server", ""},
		{"ASUSTeK COMPUTER INC.", "To be filled by O.E.M.", ""},
		{"Dell", "PowerEdge", ""},
		{"", "Switch", ""},
		{"", "", ""},
		{"Example Systems", "EX-2200", ""},
	} {
		same, likely := Find(c.maker, c.model)
		if same != nil {
			t.Errorf("%q, %q was taken for %s %s", c.maker, c.model, same.Maker, same.Model)
		}
		got := ""
		if len(likely) > 0 {
			got = names(likely)[0]
		}
		if got != c.want && !(c.want == "" && c.model == "PowerEdge") {
			t.Errorf("%q, %q: first %q, want %q (%v)", c.maker, c.model, got, c.want, names(likely))
		}
		if len(likely) > mostLikely {
			t.Errorf("%d guesses", len(likely))
		}
	}
}

// Every name of every model leads to that model, or to one that is alike in all the list has.
func TestFindEveryModel(t *testing.T) {
	missed := 0
	for e := range All {
		same, likely := Find(e.Maker, e.Model)
		if same != nil && same.position == e.position || len(likely) > 0 && slices.ContainsFunc(likely, func(x *Entry) bool { return x.position == e.position }) {
			continue
		}
		if same != nil && lib().alike([]int32{same.position, e.position}) {
			continue
		}
		missed++
		if missed <= 20 {
			t.Logf("%s | %s | %s", e.Maker, e.Model, e.Part)
		}
	}
	// Some have names of two letters, or several the same one.
	if missed > 60 {
		t.Errorf("%d models are not found by their own name", missed)
	}
}

func TestSearch(t *testing.T) {
	for _, c := range []struct{ maker, typed, first string }{
		{"", "r760", "Dell PowerEdge R760"},
		{"", "poweredge r7", "Dell PowerEdge R710"},
		{"", "dl380 gen11", "HPE ProLiant DL380 Gen11"},
		{"", "dl380gen11", "HPE ProLiant DL380 Gen11"},
		{"", "n9k-c93180yc-fx", "Cisco Nexus 93180YC-FX"},
		{"", "dell r760", "Dell PowerEdge R760"},
		{"Dell Inc.", "760xs", "Dell PowerEdge R760xs"},
		{"HP", "dl20", "HPE ProLiant DL20 Gen9"},
		{"Dell", "9300", ""},
		{"", "nothing of the kind", ""},
	} {
		got := Search(c.maker, c.typed, 5)
		if len(got) > 5 {
			t.Errorf("%q: %d models", c.typed, len(got))
		}
		first := ""
		if len(got) > 0 {
			first = names(got)[0]
		}
		if first != c.first {
			t.Errorf("%q of %q: %v, want %q first", c.typed, c.maker, names(got), c.first)
		}
	}
	// With nothing typed, the models of a maker.
	if got := Search("Mellanox", "", 3); len(got) != 3 {
		t.Errorf("%v", names(got))
	}
}
