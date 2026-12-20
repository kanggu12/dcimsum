package drift

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/facts"
)

// side is a device that was read every way, with facts written as JSON.
func side(record map[string]any, seen map[string]string) CompareSide {
	s := CompareSide{Record: record, Facts: map[string][]byte{}, Missing: map[string]string{}, Read: map[string]bool{"ssh": true, "bmc": true}}
	for k, v := range seen {
		s.Facts[k] = []byte(v)
	}
	return s
}

// said writes the lines of a comparison one under the other: what differs has a *, what every
// machine has of its own an =, and an odd value a ! with the columns it is odd in.
func said(rows []CompareRow) string {
	var b strings.Builder
	for _, r := range rows {
		mark := " "
		if r.Differs {
			mark = "*"
		} else if r.Own {
			mark = "="
		}
		fmt.Fprintf(&b, "%s %s %s", mark, r.Key, r.Part)
		for _, c := range r.Cells {
			v := fmt.Sprint(c.Value)
			if c.Value == nil {
				v = c.Why
			}
			if c.Odd {
				v = "!" + strings.Join(c.OddIn, ",") + " " + v
			}
			fmt.Fprintf(&b, " | %s", v)
		}
		b.WriteString("\n")
	}
	return b.String()
}

func check(t *testing.T, sides []CompareSide, want string) {
	t.Helper()
	got := said(Compare(sides, strings.Compare))
	if want = strings.TrimLeft(strings.ReplaceAll(want, "\t", ""), "\n"); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCompare(t *testing.T) {
	a := side(map[string]any{"kind": "server", "role": "GPU", "serial": "SN1", "height_u": int64(8), "tags": []any{"a", "b"}}, map[string]string{
		"system.serial": `"SN1"`, "system.manufacturer": `"Dell Inc."`, "memory.total_bytes": `1081000000000`, "kernel.release": `"6.8.0-45-generic"`, "cpu.threads": `128`,
		"kernel.cmdline": `"root=UUID=0a1b2c3d-0001-4000-8000-0a1b2c3d4e5f ro quiet"`, "system.sku": `"To Be Filled By O.E.M."`, "uptime.seconds": `5`,
	})
	b := side(map[string]any{"kind": "server", "role": "GPU", "serial": "SN2", "height_u": int64(8), "tags": []any{"b", "a"}}, map[string]string{
		// The memory the kernel left of the same modules, and the maker as the BMC writes it.
		"system.serial": `"SN2"`, "bmc.system.manufacturer": `"DELL"`, "memory.total_bytes": `1080000000000`, "kernel.release": `"6.8.0-45-generic"`, "cpu.threads": `127`,
		"kernel.cmdline": `"root=UUID=0a1b2c3d-0002-4000-8000-0a1b2c3d4e5f ro quiet"`, "bios.version": `"2.1"`,
	})
	c := side(map[string]any{"kind": "server", "role": "", "serial": "SN3", "height_u": int64(8)}, map[string]string{
		"system.serial": `"SN3"`, "system.manufacturer": `"Dell EMC"`, "memory.total_bytes": `540000000000`, "kernel.release": `"6.8.0-31-generic"`, "cpu.threads": `128`,
		"kernel.cmdline": `"root=UUID=0a1b2c3d-0003-4000-8000-0a1b2c3d4e5f ro quiet iommu=pt"`,
	})
	c.Missing["bios.version"] = "needs_root"
	check(t, []CompareSide{a, b, c}, `
		  record.kind  | server | server | server
		* record.role  | GPU | GPU | ! none
		= record.serial  | SN1 | SN2 | SN3
		  record.height_u  | 8 | 8 | 8
		* record.tags  | [a b] | [b a] | ! none
		* bios.version  | none | ! 2.1 | needs_root
		  system.manufacturer  | Dell Inc. | DELL | Dell EMC
		= system.serial  | SN1 | SN2 | SN3
		* cpu.threads  | 128 | ! 127 | 128
		* memory.total_bytes  | 1.081e+12 | 1.08e+12 | ! 5.4e+11
		* kernel.cmdline  | root=UUID=0a1b2c3d-0001-4000-8000-0a1b2c3d4e5f ro quiet | root=UUID=0a1b2c3d-0002-4000-8000-0a1b2c3d4e5f ro quiet | ! root=UUID=0a1b2c3d-0003-4000-8000-0a1b2c3d4e5f ro quiet iommu=pt
		* kernel.release  | 6.8.0-45-generic | 6.8.0-45-generic | ! 6.8.0-31-generic
	`)
	// Of two, the second is held against the first; one that was never read differs in nothing.
	never := CompareSide{}
	got := said(Compare([]CompareSide{a, c, never}, strings.Compare))
	for _, line := range []string{"* cpu.threads", "* kernel.release  | 6.8.0-45-generic | ! 6.8.0-31-generic | not_collected\n", "  system.manufacturer  | Dell Inc. | Dell EMC | not_collected\n"} {
		if strings.Contains(got, line) == strings.HasPrefix(line, "* cpu") {
			t.Errorf("%q in\n%s", line, got)
		}
	}
}

// Parts are put beside each other by their place.
func TestCompareParts(t *testing.T) {
	a := side(nil, map[string]string{
		"memory.dimms": `[{"slot":"A1","size_bytes":68719476736,"manufacturer":"Samsung","part_number":"M321R8GA0BB0","serial":"1"},{"slot":"A2","size_bytes":68719476736,"manufacturer":"Samsung","part_number":"M321R8GA0BB0","serial":"2"},{"slot":"B1","size_bytes":0}]`,
		"gpu.devices":  `[{"index":0,"uuid":"GPU-a0","name":"NVIDIA H100","vbios_version":"96.00.74"},{"index":1,"uuid":"GPU-a1","name":"NVIDIA H100","vbios_version":"96.00.74"}]`,
		"ports.listening": `[{"endpoint":"tcp 10.0.0.1:22","protocol":"tcp","address":"10.0.0.1","port":22,"process":"sshd"},{"endpoint":"tcp 0.0.0.0:41712","protocol":"tcp","address":"0.0.0.0","port":41712,"process":"rpc.statd"},
			{"endpoint":"tcp 127.0.0.1:631","protocol":"tcp","address":"127.0.0.1","port":631,"process":"cupsd"}]`,
		"services.running": `[{"name":"user@1000.service","state":"running"},{"name":"sshd.service","state":"running"}]`,
		"config.files":     `[{"path":"/etc/sysctl.conf","lines":2,"content":"vm.swappiness=1\n"}]`,
		"bmc.sensors":      `[{"name":"Inlet","kind":"temperature","value":21}]`,
	})
	b := side(nil, map[string]string{
		"memory.dimms":     `[{"slot":"A1","size_bytes":68719476736,"manufacturer":"Samsung Electronics","part_number":"M321R8GA0PB0","serial":"3"}]`,
		"gpu.devices":      `[{"index":0,"uuid":"GPU-b0","name":"NVIDIA H100","vbios_version":"96.00.74"}]`,
		"ports.listening":  `[{"endpoint":"tcp 10.0.0.2:22","protocol":"tcp","address":"10.0.0.2","port":22,"process":"sshd"}]`,
		"services.running": `[{"name":"sshd.service","state":"running"}]`,
		"config.files":     `[{"path":"/etc/sysctl.conf","lines":2,"content":"vm.swappiness=60\n"}]`,
	})
	check(t, []CompareSide{a, b}, `
		* memory.dimms A1 | map[manufacturer:Samsung part_number:M321R8GA0BB0 size_bytes:6.8719476736e+10] | !part_number map[manufacturer:Samsung Electronics part_number:M321R8GA0PB0 size_bytes:6.8719476736e+10]
		* memory.dimms A2 | map[manufacturer:Samsung part_number:M321R8GA0BB0 size_bytes:6.8719476736e+10] | ! none
		  gpu.devices 0 | map[name:NVIDIA H100 vbios_version:96.00.74] | map[name:NVIDIA H100 vbios_version:96.00.74]
		* gpu.devices 1 | map[name:NVIDIA H100 vbios_version:96.00.74] | ! none
		* config.files /etc/sysctl.conf | map[content:A lines:2] | !content map[content:B lines:2]
		  ports.listening tcp 22 | map[process:sshd] | map[process:sshd]
		  services.running sshd.service | map[state:running] | map[state:running]
	`)
	// A table that could not be read says so, and is no difference.
	b.Facts, b.Missing = map[string][]byte{}, map[string]string{"memory.dimms": "needs_root"}
	for _, r := range Compare([]CompareSide{a, b}, strings.Compare) {
		if r.Key == "memory.dimms" && (r.Differs || r.Cells[1].Why != "needs_root") {
			t.Errorf("%+v", r)
		}
	}
}

// The keys this file names are in the catalog, and every group has its place.
func TestCompareNames(t *testing.T) {
	var keys []string
	for k, bmc := range compareTwins {
		keys = append(keys, k, bmc)
	}
	for k, table := range compareTables {
		f, _ := facts.Lookup(k)
		for _, c := range append(slices.Clone(table.hide), table.by) {
			if c != "" && !slices.ContainsFunc(f.Columns, func(col facts.Column) bool { return col.Key == c }) {
				t.Errorf("%s has no column %s", k, c)
			}
		}
		keys = append(keys, k)
	}
	for _, k := range slices.Concat(keys, ownFacts, compareLeft) {
		if _, ok := facts.Lookup(k); !ok {
			t.Errorf("there is no fact %s", k)
		}
	}
	for _, f := range facts.All() {
		if !slices.Contains(compareGroups, f.Group) {
			t.Errorf("the group %s of %s has no place", f.Group, f.Key)
		}
	}
}
