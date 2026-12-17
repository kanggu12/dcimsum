package parse

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/facts"
)

// fixture reads a file of testdata.
func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sec is one section of a made-up probe run.
type sec struct{ name, code, out string }

// build writes a probe run: the meta section with the given root state, then the sections, then
// the end line unless the run is to look cut off.
func build(root string, complete bool, ss ...sec) []byte {
	var b strings.Builder
	b.WriteString("@@dcimsum probe 0 t@@\nversion=1\nuid=0\nuser=root\nroot=" + root + "\ntimeout=timeout -k 2 10\n")
	for _, s := range ss {
		b.WriteString("@@dcimsum " + s.name + " " + s.code + " t@@\n")
		if s.out != "" {
			b.WriteString(strings.TrimSuffix(s.out, "\n") + "\n")
		}
	}
	if complete {
		b.WriteString("@@dcimsum end 0 t@@\n")
	}
	return []byte(b.String())
}

// fileSec is a section whose output is a testdata file.
func fileSec(t *testing.T, name, file string) sec {
	return sec{name, "0", string(fixture(t, file))}
}

// probeRuns are the whole runs in testdata/probe.
func probeRuns(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join("testdata", "probe", "*.txt"))
	if err != nil || len(names) == 0 {
		t.Fatalf("no probe runs in testdata: %v", err)
	}
	return names
}

// checkValue tells whether a value is of a catalog type, as the parsers must give it.
func checkValue(t *testing.T, where string, typ facts.Type, v any) {
	t.Helper()
	ok := false
	switch typ {
	case facts.String:
		_, ok = v.(string)
	case facts.Integer:
		_, ok = v.(int64)
	case facts.Number:
		_, ok = v.(float64)
	case facts.Bool:
		_, ok = v.(bool)
	case facts.List:
		var l []any
		if l, ok = v.([]any); ok {
			for _, e := range l {
				if _, s := e.(string); !s {
					ok = false
				}
			}
		}
	}
	if !ok {
		t.Errorf("%s: %T %v is not a %s", where, v, v, typ)
	}
}

// checkContract checks a result against the facts catalog: every key reported or missing is in
// the catalog as an SSH fact, every value has the catalog's type, every row of a table has
// exactly the catalog's columns, and no key is both reported and missing.
func checkContract(t *testing.T, name string, res *collect.Result) {
	t.Helper()
	for k, v := range res.Facts {
		f, ok := facts.Lookup(k)
		if !ok {
			t.Errorf("%s: %s is not in the facts catalog", name, k)
			continue
		}
		if f.Source != "ssh" {
			t.Errorf("%s: %s is a %s fact", name, k, f.Source)
		}
		if _, both := res.Missing[k]; both {
			t.Errorf("%s: %s is both reported and missing", name, k)
		}
		if f.Type != facts.Table {
			checkValue(t, name+": "+k, f.Type, v)
			continue
		}
		rows, ok := v.([]any)
		if !ok {
			t.Errorf("%s: %s is a %T, not a list of rows", name, k, v)
			continue
		}
		seen := map[any]bool{}
		for i, r := range rows {
			m, ok := r.(map[string]any)
			if !ok {
				t.Errorf("%s: %s row %d is a %T", name, k, i, r)
				continue
			}
			if len(m) != len(f.Columns) {
				t.Errorf("%s: %s row %d has %d columns, the catalog %d: %v", name, k, i, len(m), len(f.Columns), m)
			}
			for _, c := range f.Columns {
				cv, ok := m[c.Key]
				if !ok {
					t.Errorf("%s: %s row %d has no %s", name, k, i, c.Key)
					continue
				}
				checkValue(t, name+": "+k+"."+c.Key, c.Type, cv)
			}
			// The identity column tells the rows apart, or two runs cannot be compared.
			if id := m[f.Identity]; seen[id] {
				t.Errorf("%s: %s has two rows with %s %v", name, k, f.Identity, id)
			} else {
				seen[id] = true
			}
		}
	}
	for k, why := range res.Missing {
		f, ok := facts.Lookup(k)
		if !ok || f.Source != "ssh" {
			t.Errorf("%s: missing %s is not an SSH fact of the catalog", name, k)
		}
		switch why {
		case NeedsRoot, NotInstalled, Unsupported, Failed:
		default:
			t.Errorf("%s: %s is missing for %q", name, k, why)
		}
	}
}

// TestCatalogContract parses every whole run and checks the result against the catalog, and
// that every SSH fact of the catalog is either reported or missing with a reason: a fact that a
// parser silently stopped giving would otherwise leave a blank on a page.
func TestCatalogContract(t *testing.T) {
	for _, path := range probeRuns(t) {
		name := filepath.Base(path)
		res := Parse(fixture(t, filepath.Join("probe", name)))
		checkContract(t, name, res)
		for _, f := range facts.All() {
			if f.Source != "ssh" {
				continue
			}
			_, reported := res.Facts[f.Key]
			_, missing := res.Missing[f.Key]
			if !reported && !missing {
				t.Errorf("%s: %s is neither reported nor missing", name, f.Key)
			}
		}
	}
}

// TestEmptyOutput: nothing at all (a shell that died at once) gives no facts and a partial run,
// so that nothing stored is deleted.
func TestEmptyOutput(t *testing.T) {
	res := Parse(nil)
	if len(res.Facts) != 0 || !res.Partial {
		t.Fatalf("facts %v partial %v", res.Facts, res.Partial)
	}
	if res.Addresses != nil || res.Neighbors != nil {
		t.Fatal("an empty run must not replace the address and neighbor indexes")
	}
	checkContract(t, "empty", res)
}

// TestCutOutput: a run cut off in the middle keeps what it read and is partial.
func TestCutOutput(t *testing.T) {
	raw := fixture(t, "probe/rocky9.txt")
	i := strings.Index(string(raw), "@@dcimsum lspci ")
	res := Parse(raw[:i])
	if !res.Partial {
		t.Fatal("a cut run must be partial")
	}
	if res.Facts["os.hostname"] != "probe-rocky9" {
		t.Fatalf("hostname %v", res.Facts["os.hostname"])
	}
	if _, ok := res.Facts["pci.devices"]; ok {
		t.Fatal("pci.devices came from a section after the cut")
	}
	if res.Missing["pci.devices"] != Failed {
		t.Fatalf("pci.devices missing as %q", res.Missing["pci.devices"])
	}
	checkContract(t, "cut", res)
}

// expect checks reported values.
func expect(t *testing.T, name string, res *collect.Result, want map[string]any) {
	t.Helper()
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if got := res.Facts[k]; got != want[k] {
			t.Errorf("%s: %s = %#v, want %#v (missing: %q)", name, k, got, want[k], res.Missing[k])
		}
	}
}

// expectMissing checks the reasons facts are missing.
func expectMissing(t *testing.T, name string, res *collect.Result, want map[string]string) {
	t.Helper()
	for k, why := range want {
		if got := res.Missing[k]; got != why {
			t.Errorf("%s: %s missing as %q, want %q (value %v)", name, k, got, why, res.Facts[k])
		}
	}
}

// rows is a table fact's rows.
func rows(t *testing.T, res *collect.Result, key string) []map[string]any {
	t.Helper()
	l, ok := res.Facts[key].([]any)
	if !ok {
		t.Fatalf("%s is %T (missing: %q)", key, res.Facts[key], res.Missing[key])
	}
	out := make([]map[string]any, 0, len(l))
	for _, r := range l {
		out = append(out, r.(map[string]any))
	}
	return out
}

// find is the row of a table whose column has a value.
func find(rs []map[string]any, col string, v any) map[string]any {
	for _, r := range rs {
		if r[col] == v {
			return r
		}
	}
	return nil
}

// TestRocky9 checks a run as root on Rocky Linux 9 in a container.
func TestRocky9(t *testing.T) {
	res := Parse(fixture(t, "probe/rocky9.txt"))
	expect(t, "rocky9", res, map[string]any{
		"ssh.sudo":          "root",
		"os.hostname":       "probe-rocky9",
		"os.fqdn":           "probe-rocky9",
		"os.id":             "rocky",
		"kernel.arch":       "x86_64",
		"time.synchronized": false,
		"time.stratum":      int64(0),
		"gpu.count":         int64(0),
	})
	if res.Partial {
		t.Errorf("a complete run in a container is partial: missing %v", res.Missing)
	}
	if res.SudoUsed {
		t.Error("root needs no sudo")
	}
	if v, _ := res.Facts["os.version"].(string); !strings.HasPrefix(v, "9.") {
		t.Errorf("os.version %q", v)
	}
	if n, _ := res.Facts["memory.total_bytes"].(int64); n < 1<<30 {
		t.Errorf("memory.total_bytes %d", n)
	}
	if n, _ := res.Facts["cpu.threads"].(int64); n < 1 {
		t.Errorf("cpu.threads %d", n)
	}
	// The container has no firmware tables and no systemd; lldpd is not packaged for Rocky.
	expectMissing(t, "rocky9", res, map[string]string{
		"system.serial":    Unsupported,
		"memory.dimms":     Unsupported,
		"services.running": Unsupported,
		"time.timezone":    Unsupported,
		"lldp.neighbors":   NotInstalled,
	})
	// No NVIDIA device in lspci and no nvidia-smi: no GPUs, which is a value, not a gap.
	if _, ok := res.Missing["gpu.devices"]; ok {
		t.Errorf("gpu.devices missing as %q", res.Missing["gpu.devices"])
	}
	disks := rows(t, res, "storage.disks")
	if len(disks) == 0 || find(disks, "name", "sda") == nil {
		t.Errorf("disks %v", disks)
	}
	eth := find(rows(t, res, "net.interfaces"), "name", "eth0")
	if eth == nil || eth["mac"] != "02:00:00:00:01:09" || eth["mtu"] != int64(1500) {
		t.Fatalf("eth0 %v", eth)
	}
	if find(rows(t, res, "net.interfaces"), "name", "lo") != nil {
		t.Error("the loopback is listed")
	}
	found := false
	for _, a := range res.Addresses {
		if a.Interface == "eth0" && strings.HasPrefix(a.Address, "172.") && strings.Contains(a.Address, "/") && a.MAC == "02:00:00:00:01:09" {
			found = true
		}
	}
	if !found {
		t.Errorf("addresses %v", res.Addresses)
	}
	ssh := find(rows(t, res, "ports.listening"), "endpoint", "tcp 0.0.0.0:22")
	if ssh == nil || ssh["process"] != "sshd" || ssh["port"] != int64(22) || ssh["pid"] == int64(0) {
		t.Errorf("port 22 %v", ssh)
	}
	ps := rows(t, res, "processes.top")
	if len(ps) == 0 {
		t.Fatal("no processes")
	}
	for _, p := range ps {
		if a := p["args"].(string); strings.Contains(a, "ps -ww") || strings.Contains(a, "head -n 16") || strings.Contains(a, "coreutils-prog-shebang") {
			t.Errorf("the probe's own process is listed: %v", p)
		}
	}
	if find(ps, "command", "chronyd") == nil {
		t.Errorf("chronyd is not among %v", ps)
	}
	if ib := rows(t, res, "ib.ports"); len(ib) != 0 {
		t.Errorf("ib ports %v", ib)
	}
	if fs := rows(t, res, "storage.filesystems"); find(fs, "mount", "/") != nil {
		t.Errorf("the container's overlay root is listed: %v", fs)
	}
}

// TestDistributions checks the values each distribution's run must give.
func TestDistributions(t *testing.T) {
	for _, c := range []struct{ file, id, lsblk string }{
		{"ubuntu2404.txt", "ubuntu", "lsblk"},
		{"debian12-lldp.txt", "debian", "lsblk"},
		{"leap156.txt", "opensuse-leap", "partitions"},
		{"alpine3.txt", "alpine", "lsblk"},
		{"alpine3-busybox.txt", "alpine", "partitions"},
	} {
		res := Parse(fixture(t, "probe/"+c.file))
		if res.Facts["os.id"] != c.id {
			t.Errorf("%s: os.id %v", c.file, res.Facts["os.id"])
		}
		if res.Partial {
			t.Errorf("%s: partial, missing %v", c.file, res.Missing)
		}
		// x86 cpuinfo has the sockets too, so they are known without lscpu.
		for _, k := range []string{"os.hostname", "kernel.release", "cpu.model", "cpu.threads", "cpu.sockets", "cpu.cores", "memory.total_bytes", "uptime.seconds", "load.avg_1m", "kernel.cmdline"} {
			if _, ok := res.Facts[k]; !ok {
				t.Errorf("%s: no %s (missing: %q)", c.file, k, res.Missing[k])
			}
		}
		disks := rows(t, res, "storage.disks")
		if d := find(disks, "name", "sda"); d == nil || d["size_bytes"].(int64) <= 0 {
			t.Errorf("%s: disks from %s: %v", c.file, c.lsblk, disks)
		}
		for _, d := range disks {
			if strings.HasPrefix(d["name"].(string), "ram") {
				t.Errorf("%s: a RAM disk is listed: %v", c.file, d)
			}
		}
		if len(rows(t, res, "net.interfaces")) == 0 || len(res.Addresses) == 0 {
			t.Errorf("%s: no interfaces or addresses", c.file)
		}
		// A container where nothing but the probe runs has no processes to list once the
		// probe's own are left out; the list is there, and empty.
		for _, p := range rows(t, res, "processes.top") {
			if a := p["args"].(string); a == "sh -s" || strings.Contains(a, "timeout -k 2 10") || strings.Contains(a, "ps -") {
				t.Errorf("%s: the probe's own process is listed: %v", c.file, p)
			}
		}
	}
}

// TestBusybox checks the forms only busybox prints.
func TestBusybox(t *testing.T) {
	res := Parse(fixture(t, "probe/alpine3-busybox.txt"))
	expectMissing(t, "busybox", res, map[string]string{
		"pci.devices":      NotInstalled,
		"services.running": NotInstalled,
		"time.timezone":    NotInstalled,
		"lldp.neighbors":   NotInstalled,
		"memory.dimms":     NotInstalled,
		"gpu.devices":      NotInstalled,
	})
	ps := rows(t, res, "processes.top")
	for _, p := range ps {
		if p["rss_bytes"].(int64) < 0 || p["elapsed_seconds"].(int64) < 0 {
			t.Errorf("process %v", p)
		}
		if a := p["args"].(string); strings.Contains(a, "ps -o pid") {
			t.Errorf("the probe's own ps is listed: %v", p)
		}
	}
	// busybox ip prints the text form; the address still comes with its prefix.
	if len(res.Addresses) == 0 || !strings.Contains(res.Addresses[0].Address, "/") {
		t.Errorf("addresses %v", res.Addresses)
	}
	// busybox netstat lists no ports in a container with nothing listening: an empty list.
	if l := rows(t, res, "ports.listening"); len(l) != 0 {
		t.Errorf("ports %v", l)
	}
}

// TestSudo checks a run through sudo and one where sudo was refused.
func TestSudo(t *testing.T) {
	res := Parse(fixture(t, "probe/debian12-sudo.txt"))
	if res.Facts["ssh.sudo"] != "sudo" || !res.SudoUsed {
		t.Fatalf("sudo %v used %v", res.Facts["ssh.sudo"], res.SudoUsed)
	}
	// The root part ran as root: dmidecode answered (no tables in a container) and the user's
	// crontab in the spool was read.
	expectMissing(t, "sudo", res, map[string]string{"memory.dimms": Unsupported})
	e := find(rows(t, res, "cron.entries"), "user", "probe")
	if e == nil || e["schedule"] != "*/5 * * * *" || e["command"] != "/usr/bin/true # probe example" {
		t.Errorf("cron %v", rows(t, res, "cron.entries"))
	}

	res = Parse(fixture(t, "probe/debian12-user.txt"))
	if res.Facts["ssh.sudo"] != "refused" || res.SudoUsed {
		t.Fatalf("sudo %v used %v", res.Facts["ssh.sudo"], res.SudoUsed)
	}
	expectMissing(t, "user", res, map[string]string{
		"memory.dimms":   NeedsRoot,
		"system.serial":  NeedsRoot,
		"cpu.packages":   NeedsRoot,
		"lldp.neighbors": NeedsRoot,
	})
	if res.Partial {
		t.Errorf("a run without root is complete for what it may read: missing %v", res.Missing)
	}
	// What an ordinary user may read is all there.
	for _, k := range []string{"os.hostname", "cpu.model", "storage.disks", "net.interfaces", "ports.listening", "cron.entries"} {
		if _, ok := res.Facts[k]; !ok {
			t.Errorf("user: no %s (missing %q)", k, res.Missing[k])
		}
	}
}

// TestSpoofedSection: a process on the target that prints a header line cannot add a section,
// because it does not know the run's nonce: the line stays text of the section it is in.
func TestSpoofedSection(t *testing.T) {
	raw := build("root", true,
		sec{"hostname", "0", "real-host"},
		sec{"cmdline", "0", "ro quiet\n@@dcimsum dmidecode 0 guess@@\nHandle 0x0001, DMI type 1, 27 bytes\nSystem Information\n\tSerial Number: FAKE"},
	)
	res := Parse(raw)
	if res.Facts["os.hostname"] != "real-host" {
		t.Fatalf("hostname %q", res.Facts["os.hostname"])
	}
	if v, ok := res.Facts["system.serial"]; ok {
		t.Fatalf("a spoofed section gave system.serial %v", v)
	}
}
