package health

import "testing"

// TestLogs: each log is told by itself, an error of one part once however often it was written, at the worst of its
// levels, and the words of a kernel are not told.
func TestLogs(t *testing.T) {
	with := func(l ...LogLine) Input { i := in(); i.Log = l; return i }
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"nothing", with(), ""},
		{"one module by two names", with(
			LogLine{"bmc", "memory", "DIMM A3", "warning", "Persistent correctable memory errors detected at DIMM_A3."},
			LogLine{"bmc", "memory", "DIMM_A3", "critical", "Multi-bit memory errors detected at DIMM_A3."},
			LogLine{"bmc", "memory", "DIMM A3", "warning", "Persistent correctable memory errors detected at DIMM_A3."},
		), "critical bmc.log DIMM A3 3 (Persistent correctable memory errors detected at DIMM_A3.)"},
		{"both logs", with(
			LogLine{"os", "gpu", "0000:3b:00.0", "critical", "NVRM: Xid (PCI:0000:3b:00): 79, name=secret-model"},
			LogLine{"bmc", "pcie", "0000:3b:00.0", "critical", "A bus fatal error was detected."},
		), "critical bmc.log 0000:3b:00.0 1 (A bus fatal error was detected.); critical kernel.hardware 0000:3b:00.0 1"},
		{"no part named", with(LogLine{"bmc", "system", "", "critical", "The watchdog timer reset the system."}), "critical bmc.log system 1 (The watchdog timer reset the system.)"},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

// TestOtherMachine: a BMC is said to be another machine's only when everything known of the two disagrees.
func TestOtherMachine(t *testing.T) {
	const a, b = `"4c4c4544-0051-3010-8052-b7c04f4e3732"`, `"44454c4c-5100-1030-8052-b7c04f4e3732"`
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"the same", in("system.serial", `"AB12"`, "bmc.system.serial", `"ab12"`, "system.uuid", a, "bmc.system.uuid", a), ""},
		{"a UUID in the other order of bytes", in("system.serial", `"NODE-3"`, "bmc.system.serial", `"CHASSIS-1"`, "system.uuid", a, "bmc.system.uuid", b), ""},
		{"one thing differs and nothing else is known", in("system.serial", `"AB12"`, "bmc.system.serial", `"CD34"`), ""},
		{"all differs", in("system.serial", `"AB12"`, "bmc.system.serial", `"CD34"`, "system.uuid", a, "bmc.system.uuid", `"00000000-1111-2222-3333-444444444444"`), "critical bmc.other_machine CD34 (AB12)"},
		{"a port both know", in("system.serial", `"AB12"`, "bmc.system.serial", `"CD34"`, "system.uuid", a, "bmc.system.uuid", `"00000000-1111-2222-3333-444444444444"`,
			"net.interfaces", `[{"name":"eno1","mac":"02:00:00:00:00:01"}]`, "bmc.nics", `[{"name":"NIC.1","mac":"02:00:00:00:00:01"}]`), ""},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// TestPartsAndLinks: what the BMC says of modules and GPUs, a link with fewer lanes than it could have, and a tool
// that does not answer.
func TestPartsAndLinks(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Input
		want string
	}{
		{"a module", in("bmc.health", `"critical"`, "bmc.dimms", `[{"name":"DIMM.Socket.A3","health":"critical","part_number":"M321R8GA0BB0"},{"name":"DIMM.Socket.A4","health":"ok"}]`), "critical dimm DIMM.Socket.A3 (M321R8GA0BB0)"},
		{"a GPU", in("bmc.gpus", `[{"name":"GPU_SXM_5","health":"warning","model":"EX-G80"}]`), "warning gpu_fault GPU_SXM_5 (EX-G80)"},
		{"half the lanes", in("pci.devices", `[{"slot":"0000:5e:00.0","class_id":"0108","vendor_id":"144d"},{"slot":"0000:3b:00.0","class_id":"0302","vendor_id":"10de"},{"slot":"0000:00:1c.0","class_id":"0604","vendor_id":"8086"}]`,
			"pci.links", `[{"slot":"0000:5e:00.0","width":2,"width_max":4},{"slot":"0000:3b:00.0","width":8,"width_max":16},{"slot":"0000:00:1c.0","width":1,"width_max":4}]`), "warning pci_link 0000:5e:00.0 2 (x4)"},
		{"the driver hangs", in("system.stuck", `["nvidia-smi","df"]`), "critical tool.stuck nvidia-smi; warning tool.stuck df"},
		{"a file server is gone", in("storage.hung_mounts", `["/home"]`, "storage.filesystems", `[{"mount":"/","source":"/dev/sda1","size_bytes":100,"used_bytes":10,"available_bytes":90},{"mount":"/home","source":"nas1:/home","size_bytes":null,"used_bytes":null,"available_bytes":null}]`), "critical filesystem.hung /home (nas1:/home)"},
	} {
		if got := say(Check(c.in)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}
