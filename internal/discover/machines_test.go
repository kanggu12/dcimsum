package discover

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

func text(s string) *string { return &s }
func number(n int64) *int64 { return &n }

// os and board are finds of the two sides.
func osAt(address, host, serial string) model.ScanFind {
	return model.ScanFind{Side: model.SideSSH, Address: address, Port: 22, Hostname: host, Serial: serial, Fingerprint: "key of " + address}
}

func boardAt(address, serial string) model.ScanFind {
	return model.ScanFind{Side: model.SideBMC, Address: address, Port: 443, Redfish: "1.15.0", Serial: serial, Fingerprint: "cert of " + address}
}

// told is a machine in one line: its addresses, what it is, and what would change.
func told(m Machine) string {
	s := "-"
	if m.SSH != nil {
		s = m.SSH.Address
	}
	if len(m.Also) > 0 {
		s += "(" + strings.Join(m.Also, ",") + ")"
	}
	if m.BMC != nil {
		s += "+" + m.BMC.Address
	}
	s += " " + m.State
	if m.Device != nil {
		s += " " + m.Device.Name + " by " + m.By
	}
	for _, c := range m.Changes {
		s += fmt.Sprintf(" %s:%s>%s", c.Field, c.From, c.To)
		if c.InUse != nil {
			s += "(" + c.InUse.Name + ")"
		}
	}
	for _, t := range m.Twins {
		s += " twin " + t.Name
	}
	return s
}

func TestSortOut(t *testing.T) {
	with := func(f model.ScanFind, set func(*model.ScanFind)) model.ScanFind { set(&f); return f }
	const card, other = "00:11:22:33:44:55", "00:11:22:33:44:66"
	// Docker gives every machine's bridge this one.
	const made = "02:42:ac:11:00:01"
	const uuid, swapped = "37323730-3231-4d32-3234-303153304e47", "30373237-3132-324d-3234-303153304e47"
	for _, c := range []struct {
		name  string
		scan  model.Scan
		finds []model.ScanFind
		known []store.Known
		keys  []store.TrustedKey
		want  []string
	}{
		{"nothing is known without signing in", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "", ""), boardAt("192.0.2.9", "")}, nil, nil,
			[]string{"-+192.0.2.9 new", "192.0.2.10 new"}},
		{"the two sides of a machine by its serial number", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "a", "S1"), boardAt("192.0.2.110", "s1 "), boardAt("192.0.2.111", "S2")}, nil, nil,
			[]string{"192.0.2.10+192.0.2.110 new", "-+192.0.2.111 new"}},
		{"the two sides by a UUID whose bytes are turned", model.Scan{},
			[]model.ScanFind{
				with(osAt("192.0.2.10", "a", "S1"), func(f *model.ScanFind) { f.UUID = uuid }),
				with(osAt("192.0.2.11", "b", "S1"), func(f *model.ScanFind) { f.UUID = "other" }),
				with(boardAt("192.0.2.110", "S1"), func(f *model.ScanFind) { f.UUID = swapped }),
			}, nil, nil,
			[]string{"192.0.2.10+192.0.2.110 new", "192.0.2.11 new"}},
		{"a serial number of two boards joins neither", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "a", "S1"), boardAt("192.0.2.110", "S1"), boardAt("192.0.2.111", "S1")}, nil, nil,
			[]string{"192.0.2.10 new", "-+192.0.2.110 new", "-+192.0.2.111 new"}},
		{"one system at two addresses", model.Scan{},
			[]model.ScanFind{
				with(osAt("192.0.2.10", "a", ""), func(f *model.ScanFind) { f.MACs = model.Tags{card, made} }),
				with(osAt("198.51.100.10", "a", ""), func(f *model.ScanFind) { f.MACs = model.Tags{card, made} }),
				// Another machine: only the bridge is the same.
				with(osAt("192.0.2.11", "a", ""), func(f *model.ScanFind) { f.MACs = model.Tags{made, other} }),
			}, nil, nil,
			[]string{"192.0.2.10(198.51.100.10) new", "192.0.2.11 new"}},
		{"recorded at its address", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "", ""), boardAt("192.0.2.110", "")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), BMCAddress: text("https://192.0.2.110/")}}, nil,
			[]string{"192.0.2.10+192.0.2.110 recorded a by address"}},
		{"moved, told by its serial number", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.20", "a", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), Serials: []string{"S1"}}}, nil,
			[]string{"192.0.2.20 moved a by serial host_ip:192.0.2.10>192.0.2.20"}},
		{"moved, told by a MAC address", model.Scan{},
			[]model.ScanFind{with(osAt("192.0.2.20", "a", ""), func(f *model.ScanFind) { f.MACs = model.Tags{made, card} })},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), MACs: []string{card, made}}, {ID: 2, Name: "b", MACs: []string{made}}}, nil,
			[]string{"192.0.2.20 moved a by mac host_ip:192.0.2.10>192.0.2.20"}},
		{"moved, told by its host key alone", model.Scan{},
			[]model.ScanFind{with(osAt("192.0.2.20", "", ""), func(f *model.ScanFind) { f.Fingerprint = "K" })},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10")}}, []store.TrustedKey{{Address: "192.0.2.10", Port: 22, Fingerprint: "K"}},
			[]string{"192.0.2.20 moved a by key host_ip:192.0.2.10>192.0.2.20"}},
		{"a host key of two machines tells neither", model.Scan{},
			[]model.ScanFind{with(osAt("192.0.2.20", "", ""), func(f *model.ScanFind) { f.Fingerprint = "K" }), with(osAt("192.0.2.21", "", ""), func(f *model.ScanFind) { f.Fingerprint = "K" })},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10")}}, []store.TrustedKey{{Address: "192.0.2.10", Port: 22, Fingerprint: "K"}},
			[]string{"192.0.2.20 new", "192.0.2.21 new"}},
		{"two that swapped addresses", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "b", "S2"), osAt("192.0.2.11", "a", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), Serials: []string{"S1"}}, {ID: 2, Name: "b", HostIP: text("192.0.2.11"), Serials: []string{"S2"}}}, nil,
			[]string{"192.0.2.10 moved b by serial host_ip:192.0.2.11>192.0.2.10(a)", "192.0.2.11 moved a by serial host_ip:192.0.2.10>192.0.2.11(b)"}},
		{"another machine with the serial number of one that is where it should be", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "a", "S1"), osAt("192.0.2.11", "b", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), Serials: []string{"S1"}}}, nil,
			[]string{"192.0.2.10 recorded a by address", "192.0.2.11 new twin a"}},
		{"a second address collection knows of", model.Scan{},
			[]model.ScanFind{osAt("198.51.100.10", "a", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), Serials: []string{"S1"}, Addresses: []string{"198.51.100.10/24"}}}, nil,
			[]string{"198.51.100.10 recorded a by serial"}},
		{"a device without a BMC on record", model.Scan{},
			[]model.ScanFind{boardAt("192.0.2.110", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10"), Serials: []string{"S1"}}}, nil,
			[]string{"-+192.0.2.110 moved a by serial bmc_address:>192.0.2.110"}},
		{"the same address another way is another machine", model.Scan{ScanInput: model.ScanInput{AccessPathID: number(7)}},
			[]model.ScanFind{osAt("192.0.2.10", "", "")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10")}}, nil,
			[]string{"192.0.2.10 new"}},
		{"a device reached another way keeps its address", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.20", "a", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("10.0.0.1"), AccessPathID: number(7), Serials: []string{"S1"}}}, nil,
			[]string{"192.0.2.20 recorded a by serial"}},
		{"two devices on record for the sides of one machine stay two", model.Scan{},
			[]model.ScanFind{osAt("192.0.2.10", "a", "S1"), boardAt("192.0.2.110", "S1")},
			[]store.Known{{ID: 1, Name: "a", HostIP: text("192.0.2.10")}, {ID: 2, Name: "a-bmc", BMCAddress: text("192.0.2.110")}}, nil,
			[]string{"192.0.2.10 recorded a by address", "-+192.0.2.110 recorded a-bmc by address"}},
		{"a BMC recorded by its name", model.Scan{},
			[]model.ScanFind{with(boardAt("192.0.2.110", ""), func(f *model.ScanFind) { f.Name = "BMC-a.example.com" })},
			[]store.Known{{ID: 1, Name: "a", BMCAddress: text("bmc-a.example.com")}}, nil,
			[]string{"-+192.0.2.110 recorded a by address"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := sortOut(&c.scan, c.finds, c.known, c.keys, nil)
			var lines []string
			for _, m := range got {
				lines = append(lines, told(m))
			}
			if strings.Join(lines, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

// What a machine is called before anyone has a say.
func TestMachineNames(t *testing.T) {
	for _, c := range []struct {
		ssh, bmc *model.ScanFind
		want     string
	}{
		{&model.ScanFind{Address: "192.0.2.1", Hostname: "cn01.cluster.example.com", Name: "dns"}, nil, "cn01"},
		{&model.ScanFind{Address: "192.0.2.1", Hostname: "localhost.localdomain", Name: "cn01.example.com"}, &model.ScanFind{Name: "bmc01"}, "cn01"},
		{&model.ScanFind{Address: "192.0.2.1"}, &model.ScanFind{Hostname: "cn01"}, "cn01"},
		{nil, &model.ScanFind{Address: "192.0.2.1", Name: "bmc01.example.com"}, "bmc01"},
		{nil, &model.ScanFind{Address: "192.0.2.1"}, "192.0.2.1"},
	} {
		m := Machine{SSH: c.ssh, BMC: c.bmc}
		m.describe()
		if m.Name != c.want {
			t.Errorf("%q, want %q", m.Name, c.want)
		}
	}
}
