package parse

import (
	"strings"
	"testing"
)

// TestDMIDecode reads the firmware tables of two servers as dmidecode 3.4 and 3.7 print them.
func TestDMIDecode(t *testing.T) {
	for _, v := range []string{"3.4", "3.7"} {
		// DDR4: an Intel server, 16 of 24 slots filled with 32 GiB modules.
		res := Parse(build("root", true, fileSec(t, "dmidecode", "sections/dmidecode-ddr4-"+v+".txt")))
		checkContract(t, "ddr4 "+v, res)
		expect(t, "ddr4 "+v, res, map[string]any{
			"system.manufacturer":    "Dell Inc.",
			"system.product":         "PowerEdge R740",
			"system.serial":          "EXMPL01",
			"chassis.type":           "Rack Mount Chassis",
			"memory.slots_total":     int64(24),
			"memory.slots_used":      int64(16),
			"memory.installed_bytes": int64(16 * 32 << 30),
		})
		if b, _ := res.Facts["bios.vendor"].(string); b == "" {
			t.Errorf("ddr4 %s: no BIOS vendor, the type 0 record was not found by its number", v)
		}
		dimms := rows(t, res, "memory.dimms")
		a1 := find(dimms, "slot", "A1")
		if a1 == nil || a1["size_bytes"] != int64(32<<30) || a1["type"] != "DDR4" || a1["speed_mts"] != int64(3200) ||
			a1["configured_speed_mts"] != int64(2933) || a1["part_number"] != "M393A4K40DB3-CWE" || a1["rank"] != int64(2) {
			t.Errorf("ddr4 %s: A1 %v", v, a1)
		}
		empty := find(dimms, "slot", "B12")
		if empty == nil || empty["size_bytes"] != int64(0) || empty["type"] != "" || empty["manufacturer"] != "" {
			t.Errorf("ddr4 %s: empty slot %v", v, empty)
		}
		cpus := rows(t, res, "cpu.packages")
		if len(cpus) != 2 || !strings.Contains(cpus[0]["model"].(string), "6248R") || cpus[0]["cores"] != int64(24) {
			t.Errorf("ddr4 %s: cpus %v", v, cpus)
		}

		// DDR5: an AMD server, two arrays whose slots are all called "DIMM 0", one larger
		// module, two empty slots. Each module has "Volatile Size" and "Logical Size" lines
		// after its "Size" line; only "Size" is the module's size.
		res = Parse(build("root", true, fileSec(t, "dmidecode", "sections/dmidecode-ddr5-"+v+".txt")))
		checkContract(t, "ddr5 "+v, res)
		expect(t, "ddr5 "+v, res, map[string]any{
			"system.manufacturer":    "Supermicro",
			"baseboard.product":      "H13DSH",
			"memory.slots_total":     int64(24),
			"memory.slots_used":      int64(22),
			"memory.installed_bytes": int64(96<<30 + 21*64<<30),
		})
		// "0123456789" is the board maker's placeholder, not a version.
		if _, ok := res.Facts["system.version"]; ok {
			t.Errorf("ddr5 %s: placeholder version %v", v, res.Facts["system.version"])
		}
		dimms = rows(t, res, "memory.dimms")
		big := find(dimms, "slot", "P0 CHANNEL A / DIMM 0")
		if big == nil || big["size_bytes"] != int64(96<<30) || big["type"] != "DDR5" || big["speed_mts"] != int64(4800) {
			t.Errorf("ddr5 %s: P0 A %v", v, big)
		}
		for _, d := range dimms {
			want := int64(64 << 30)
			switch d["bank"] {
			case "P0 CHANNEL A":
				want = 96 << 30
			case "P1 CHANNEL K", "P1 CHANNEL L":
				want = 0
			}
			if d["size_bytes"] != want {
				t.Errorf("ddr5 %s: %s is %v bytes, want %d", v, d["slot"], d["size_bytes"], want)
			}
		}
	}
}

// TestDMIFieldNames: a field is matched by its whole name at the start of the line, so the
// sizes of SMBIOS 3.3 that come before "Size" on some boards do not stand in for it.
func TestDMIFieldNames(t *testing.T) {
	out := "Handle 0x0040, DMI type 17, 92 bytes\nMemory Device\n\tLogical Size: None\n\tVolatile Size: 16 GB\n\tSize: 32 GB\n\tLocator: DIMM_A1\n\tType: DDR5\n"
	res := Parse(build("root", true, sec{"dmidecode", "0", out}))
	d := rows(t, res, "memory.dimms")
	if len(d) != 1 || d[0]["size_bytes"] != int64(32<<30) {
		t.Fatalf("dimms %v", d)
	}
}

// A board that was given no UUID has all of its bits set, which dmidecode says in words. Every such machine would
// have the same one.
func TestNoUUID(t *testing.T) {
	for _, said := range []string{"Not Settable", "Not Present"} {
		res := Parse(build("root", true, sec{"dmidecode", "0", "Handle 0x0100, DMI type 1, 27 bytes\nSystem Information\n\tManufacturer: Lenovo\n\tSerial Number: J30ABC47\n\tUUID: " + said + "\n"}))
		if v, ok := res.Facts["system.uuid"]; ok || res.Facts["system.serial"] != "J30ABC47" {
			t.Errorf("%s: a UUID of %v, serial %v", said, v, res.Facts["system.serial"])
		}
	}
}

// TestSysfsDMI reads /sys/class/dmi/id as an ordinary user sees it: no serials, which are then
// missing because root is needed, not because the machine has none.
func TestSysfsDMI(t *testing.T) {
	out := strings.Join([]string{
		"bios_date:03/14/2024", "bios_vendor:Dell Inc.", "bios_version:2.21.2", "board_name:0X0XXX",
		"board_vendor:Dell Inc.", "chassis_type:23", "chassis_vendor:Dell Inc.", "product_name:PowerEdge R650",
		"sys_vendor:Dell Inc.", "product_sku:SKU=0001;ModelName=PowerEdge R650", "board_version:A01",
		"chassis_asset_tag:", "product_family:PowerEdge",
	}, "\n")
	res := Parse(build("refused", true, sec{"dmi-id", "2", out}, sec{"dmidecode", "noroot", ""}))
	checkContract(t, "sysfs", res)
	expect(t, "sysfs", res, map[string]any{
		"system.product": "PowerEdge R650",
		"chassis.type":   "Rack Mount Chassis",
		"bios.version":   "2.21.2",
	})
	expectMissing(t, "sysfs", res, map[string]string{
		"system.serial":     NeedsRoot,
		"memory.dimms":      NeedsRoot,
		"chassis.asset_tag": Unsupported,
	})
}

// TestLscpuText reads lscpu without -J (util-linux before 2.30).
func TestLscpuText(t *testing.T) {
	res := Parse(build("root", true, sec{"lscpu", "1", "lscpu: invalid option -- 'J'"}, fileSec(t, "lscpu-text", "sections/lscpu-text-rocky9.txt")))
	expect(t, "lscpu-text", res, map[string]any{
		"cpu.vendor":     "AuthenticAMD",
		"cpu.threads":    int64(32),
		"cpu.sockets":    int64(1),
		"cpu.cores":      int64(16),
		"cpu.numa_nodes": int64(1),
		"cpu.hypervisor": "KVM",
	})
	if m, _ := res.Facts["cpu.model"].(string); !strings.HasPrefix(m, "AMD ") {
		t.Errorf("model %q", m)
	}
}

// TestCPUInfoARM reads /proc/cpuinfo of an ARM machine, whose model line is named differently.
// Typed in the layout the kernel's arm64 cpuinfo prints.
func TestCPUInfoARM(t *testing.T) {
	out := "processor\t: 0\nBogoMIPS\t: 50.00\nCPU implementer\t: 0x41\n\nprocessor\t: 1\nBogoMIPS\t: 50.00\n"
	res := Parse(build("root", true, sec{"lscpu", "absent", ""}, sec{"cpuinfo", "0", out}))
	if res.Facts["cpu.threads"] != int64(2) {
		t.Fatalf("threads %v", res.Facts["cpu.threads"])
	}
	expectMissing(t, "arm", res, map[string]string{"cpu.model": NotInstalled})
}

// TestDiskForms reads lsblk -P and /proc/partitions.
func TestDiskForms(t *testing.T) {
	res := Parse(build("root", true, sec{"lsblk", "1", "lsblk: unknown column"}, fileSec(t, "lsblk-pairs", "sections/lsblk-pairs-rocky9.txt")))
	d := rows(t, res, "storage.disks")
	sda := find(d, "name", "sda")
	if len(d) != 4 || sda == nil || sda["size_bytes"] != int64(960197124096) || sda["model"] != "EXAMPLE SSD 960G" || sda["vendor"] != "ATA" ||
		sda["serial"] != "EX0000000001" || sda["transport"] != "sata" || sda["rotational"] != false || sda["hctl"] != "0:0:0:0" {
		t.Errorf("pairs %v", d)
	}
	// Spaces inside a model come escaped as \x20.
	res = Parse(build("root", true, sec{"lsblk-pairs", "0", `NAME="nvme0n1" TYPE="disk" SIZE="100" MODEL="Some\x20Disk" ROTA="0"`}))
	if m := rows(t, res, "storage.disks")[0]; m["model"] != "Some Disk" || m["rotational"] != false {
		t.Errorf("escaped %v", m)
	}
}

// TestNetworkForms reads ip addr's text, and the PCI address and driver from sysfs links.
func TestNetworkForms(t *testing.T) {
	res := Parse(build("root", true, sec{"ip-addr", "255", "Option \"-j\" is unknown"}, fileSec(t, "ip-addr-text", "sections/ip-addr-text-rocky9.txt")))
	eth := find(rows(t, res, "net.interfaces"), "name", "eth0")
	if eth == nil || eth["mac"] != "02:00:00:00:01:09" || eth["state"] != "up" || eth["mtu"] != int64(1500) {
		t.Fatalf("eth0 %v", eth)
	}
	if len(res.Addresses) != 1 || res.Addresses[0].Address != "172.17.0.2/16" {
		t.Errorf("addresses %v", res.Addresses)
	}
	// ls -ld lines for a PCI network card in a bond, typed in the form GNU ls prints them.
	sys := strings.Join([]string{
		"/sys/class/net/ens1f0/address:02:00:00:00:00:10",
		"/sys/class/net/ens1f0/speed:25000",
		"/sys/class/net/ens1f0/duplex:full",
		"/sys/class/net/ens1f1/speed:-1",
		"lrwxrwxrwx 1 root root 0 Dec  1 10:00 /sys/class/net/ens1f0/device -> ../../../0000:3b:00.0",
		"lrwxrwxrwx 1 root root 0 Dec  1 10:00 /sys/class/net/ens1f0/device/driver -> ../../../../bus/pci/drivers/mlx5_core",
		"lrwxrwxrwx 1 root root 0 Dec  1 10:00 /sys/class/net/ens1f0/master -> ../bond0",
	}, "\n")
	ip := `[{"ifname":"ens1f0","address":"02:00:00:00:00:20","permaddr":"02:00:00:00:00:10","mtu":9000,"operstate":"UP","link_type":"ether","master":"bond0","addr_info":[]},` +
		`{"ifname":"ens1f1","address":"02:00:00:00:00:11","mtu":1500,"operstate":"DOWN","link_type":"ether","addr_info":[]},` +
		`{"ifname":"bond0","address":"02:00:00:00:00:20","mtu":9000,"operstate":"UP","link_type":"ether","linkinfo":{"info_kind":"bond"},"addr_info":[{"family":"inet","local":"10.0.0.5","prefixlen":24}]}]`
	res = Parse(build("root", true, sec{"ip-addr", "0", ip}, sec{"net-sys", "0", sys}))
	checkContract(t, "bond", res)
	nic := find(rows(t, res, "net.interfaces"), "name", "ens1f0")
	if nic == nil || nic["speed_mbps"] != int64(25000) || nic["driver"] != "mlx5_core" || nic["pci_slot"] != "0000:3b:00.0" ||
		nic["master"] != "bond0" || nic["permanent_mac"] != "02:00:00:00:00:10" || nic["duplex"] != "full" {
		t.Errorf("ens1f0 %v", nic)
	}
	if down := find(rows(t, res, "net.interfaces"), "name", "ens1f1"); down == nil || down["speed_mbps"] != int64(0) {
		t.Errorf("a port without link has a speed: %v", down)
	}
	// The bond's address, and the member found by its own (permanent) MAC.
	var bond, member bool
	for _, a := range res.Addresses {
		bond = bond || (a.Interface == "bond0" && a.Address == "10.0.0.5/24")
		member = member || (a.Interface == "ens1f0" && a.Address == "" && a.MAC == "02:00:00:00:00:10")
	}
	if !bond || !member {
		t.Errorf("addresses %v", res.Addresses)
	}
}

// TestPortForms reads ss with its header and netstat.
func TestPortForms(t *testing.T) {
	for _, c := range []struct{ name, file string }{{"ports-old", "ss-old-rocky9.txt"}, {"ports-netstat", "netstat-rocky9.txt"}} {
		res := Parse(build("root", true, sec{"ports", "1", "ss: invalid option -- 'H'"}, fileSec(t, c.name, "sections/"+c.file)))
		l := rows(t, res, "ports.listening")
		p := find(l, "endpoint", "tcp 0.0.0.0:22")
		if len(l) != 2 || p == nil || p["pid"] != int64(181) || !strings.HasPrefix(p["process"].(string), "sshd") {
			t.Errorf("%s: %v", c.name, l)
		}
	}
}

// TestPCIForms reads lspci -mm, the one-line form of old pciutils.
func TestPCIForms(t *testing.T) {
	res := Parse(build("root", true, sec{"lspci", "1", "lspci: -k: unknown option"}, fileSec(t, "lspci-mm", "sections/lspci-mm-rocky9.txt")))
	l := rows(t, res, "pci.devices")
	// Without -D the domain is left out, and -p01 (the programming interface) stands between the
	// revision and the subsystem.
	d := find(l, "slot", "0000:0a:00.0")
	if len(l) != 2 || d == nil || d["vendor"] != "Advanced Micro Devices, Inc. [AMD]" || d["vendor_id"] != "1022" || d["class_id"] != "0106" ||
		d["revision"] != "01" || d["device_id"] != "43f6" || d["subsystem_device"] != "Device" {
		t.Errorf("lspci -mm %v", l)
	}
}

// TestLLDPForms reads both JSON forms of lldpcli; -f json changes shape with the count.
func TestLLDPForms(t *testing.T) {
	res := Parse(build("root", true, sec{"lldp", "1", "lldpcli: unknown format json0"}, fileSec(t, "lldp-json", "sections/lldp-json-one.json")))
	n := rows(t, res, "lldp.neighbors")
	if len(n) != 1 || n[0]["local_port"] != "eth0" || n[0]["system_name"] != "probe-debian12-lldp" || n[0]["chassis_id"] != "02:00:00:00:0a:01" ||
		n[0]["mgmt_address"] != "172.25.0.2" || n[0]["port_description"] != "eth0" || n[0]["protocol"] != "LLDP" {
		t.Errorf("one %v", n)
	}
	res = Parse(build("root", true, sec{"lldp", "1", ""}, fileSec(t, "lldp-json", "sections/lldp-json-two.json")))
	n = rows(t, res, "lldp.neighbors")
	if len(n) != 2 || n[0]["system_name"] != "switch-b" || n[1]["local_port"] != "eth1" || n[1]["system_name"] != "switch-c" {
		t.Errorf("two %v", n)
	}
	if len(res.Neighbors) != 2 || res.Neighbors[1].SystemName != "switch-c" || res.Neighbors[1].PortID != "02:00:00:00:0c:01" {
		t.Errorf("neighbors %v", res.Neighbors)
	}
	// json0, from the whole run with two neighbors.
	res = Parse(fixture(t, "probe/debian12-lldp.txt"))
	n = rows(t, res, "lldp.neighbors")
	if len(n) != 2 || find(n, "system_name", "switch-b") == nil || find(n, "system_name", "switch-c") == nil {
		t.Errorf("json0 %v", n)
	}
	// lldpd installed but not running: nothing to say, not a fault.
	res = Parse(build("root", true, sec{"lldp", "1", "lldpcli: unable to connect to lldpd daemon"}, sec{"lldp-json", "1", "lldpcli: unable to connect to lldpd daemon"}))
	expectMissing(t, "lldpd down", res, map[string]string{"lldp.neighbors": Unsupported})
}

// TestSystemd reads systemctl, timedatectl and chronyc as a machine with systemd prints them.
func TestSystemd(t *testing.T) {
	res := Parse(build("root", true,
		fileSec(t, "services", "sections/services-systemd249.txt"),
		fileSec(t, "timedatectl", "sections/timedatectl-show-systemd249.txt"),
		fileSec(t, "chrony", "sections/chrony-tracking-synced.txt"),
	))
	checkContract(t, "systemd", res)
	s := find(rows(t, res, "services.running"), "name", "ssh.service")
	if s == nil || s["description"] != "OpenBSD Secure Shell server" || s["state"] != "running" {
		t.Errorf("ssh.service %v", s)
	}
	expect(t, "systemd", res, map[string]any{
		"time.timezone":       "Etc/UTC",
		"time.synchronized":   true,
		"time.ntp_enabled":    true,
		"time.reference":      "ntp1.example.net",
		"time.stratum":        int64(3),
		"time.offset_seconds": -0.000021384,
	})
	// timedatectl before systemd 239 has no show: the status form says the same.
	res = Parse(build("root", true,
		sec{"timedatectl", "1", "Unknown operation show."},
		fileSec(t, "timedatectl-status", "sections/timedatectl-status-systemd249.txt"),
	))
	expect(t, "status", res, map[string]any{"time.timezone": "Etc/UTC", "time.synchronized": true, "time.ntp_enabled": true})
}

// TestNvidia reads nvidia-smi's CSV.
func TestNvidia(t *testing.T) {
	res := Parse(build("root", true, fileSec(t, "nvidia", "sections/nvidia-smi-1gpu.txt")))
	checkContract(t, "nvidia", res)
	g := rows(t, res, "gpu.devices")
	if len(g) != 1 || g[0]["name"] != "NVIDIA A100-SXM4-80GB" || g[0]["serial"] != "" || g[0]["pci_slot"] != "0000:01:00.0" ||
		g[0]["memory_bytes"] != int64(81920<<20) || g[0]["power_limit_watts"] != 400.0 || g[0]["persistence_mode"] != "Enabled" {
		t.Errorf("gpu %v", g)
	}
	expect(t, "nvidia", res, map[string]any{"gpu.count": int64(1), "gpu.driver_version": "550.127.08"})
	// Several data-centre GPUs, typed in the CSV form nvidia-smi --help-query-gpu documents.
	csv := "index, name, uuid, serial, pci.bus_id, memory.total [MiB], driver_version, vbios_version, power.limit [W], persistence_mode\n" +
		"0, NVIDIA H100 80GB HBM3, GPU-00000000-0000-0000-0000-00000000000a, 1650000000001, 00000000:18:00.0, 81559, 550.54.15, 96.00.89.00.01, 700.00, Enabled\n" +
		"1, NVIDIA H100 80GB HBM3, GPU-00000000-0000-0000-0000-00000000000b, 1650000000002, 00000000:2A:00.0, 81559, 550.54.15, 96.00.89.00.01, [N/A], Enabled\n"
	res = Parse(build("root", true, sec{"nvidia", "0", csv}))
	g = rows(t, res, "gpu.devices")
	if len(g) != 2 || g[1]["pci_slot"] != "0000:2a:00.0" || g[1]["power_limit_watts"] != 0.0 || g[0]["serial"] != "1650000000001" {
		t.Errorf("gpus %v", g)
	}
	// NVIDIA cards on the bus and no nvidia-smi: the driver is not installed, and the GPUs are
	// not "none".
	lspci := "Slot:\t0000:18:00.0\nClass:\t3D controller [0302]\nVendor:\tNVIDIA Corporation [10de]\nDevice:\tGH100 [H100 SXM5 80GB] [2330]\n"
	res = Parse(build("root", true, sec{"lspci", "0", lspci}, sec{"nvidia", "absent", ""}))
	expectMissing(t, "no driver", res, map[string]string{"gpu.devices": NotInstalled, "gpu.count": NotInstalled})
	// The driver installed but not loaded.
	res = Parse(build("root", true, sec{"lspci", "0", lspci}, sec{"nvidia", "9", "NVIDIA-SMI has failed because it couldn't communicate with the NVIDIA driver."}))
	if _, ok := res.Facts["gpu.count"]; ok || res.Missing["gpu.count"] != Failed {
		t.Errorf("driver down: count %v missing %q", res.Facts["gpu.count"], res.Missing["gpu.count"])
	}
}

// TestInfiniBand reads ibstat and sysfs, typed in the layout infiniband-diags' ibstat prints and
// the kernel's sysfs ABI for InfiniBand gives.
func TestInfiniBand(t *testing.T) {
	ibstat := "CA 'mlx5_0'\n\tCA type: MT4123\n\tNumber of ports: 1\n\tFirmware version: 20.31.1014\n\tHardware version: 0\n" +
		"\tNode GUID: 0x0c42a10300000001\n\tSystem image GUID: 0x0c42a10300000001\n\tPort 1:\n\t\tState: Active\n" +
		"\t\tPhysical state: LinkUp\n\t\tRate: 200\n\t\tBase lid: 12\n\t\tLMC: 0\n\t\tSM lid: 1\n\t\tCapability mask: 0xa651e848\n" +
		"\t\tPort GUID: 0x0c42a10300000001\n\t\tLink layer: InfiniBand\n" +
		"CA 'mlx5_1'\n\tCA type: MT4123\n\tNumber of ports: 1\n\tFirmware version: 20.31.1014\n\tHardware version: 0\n" +
		"\tNode GUID: 0x0c42a10300000002\n\tSystem image GUID: 0x0c42a10300000002\n\tPort 1:\n\t\tState: Down\n" +
		"\t\tPhysical state: Disabled\n\t\tRate: 10\n\t\tBase lid: 65535\n\t\tLMC: 0\n\t\tSM lid: 0\n\t\tCapability mask: 0xa651e848\n" +
		"\t\tPort GUID: 0x0c42a10300000002\n\t\tLink layer: InfiniBand\n"
	res := Parse(build("root", true, sec{"ibstat", "0", ibstat}))
	checkContract(t, "ibstat", res)
	p := rows(t, res, "ib.ports")
	if len(p) != 2 || p[0]["port"] != "mlx5_0/1" || p[0]["state"] != "Active" || p[0]["rate_gbps"] != 200.0 || p[0]["lid"] != int64(12) ||
		p[0]["firmware"] != "20.31.1014" || p[0]["port_guid"] != "0x0c42a10300000001" || p[1]["physical_state"] != "Disabled" {
		t.Errorf("ibstat %v", p)
	}
	sys := strings.Join([]string{
		"/sys/class/infiniband/mlx5_0/fw_ver:20.31.1014",
		"/sys/class/infiniband/mlx5_0/node_guid:0c42:a103:0000:0001",
		"/sys/class/infiniband/mlx5_0/hca_type:MT4123",
		"/sys/class/infiniband/mlx5_0/ports/1/state:4: ACTIVE",
		"/sys/class/infiniband/mlx5_0/ports/1/phys_state:5: LinkUp",
		"/sys/class/infiniband/mlx5_0/ports/1/rate:200 Gb/sec (4X HDR)",
		"/sys/class/infiniband/mlx5_0/ports/1/lid:0xc",
		"/sys/class/infiniband/mlx5_0/ports/1/sm_lid:0x1",
		"/sys/class/infiniband/mlx5_0/ports/1/link_layer:InfiniBand",
		"/sys/class/infiniband/mlx5_0/ports/1/gids/0:fe80:0000:0000:0000:0c42:a103:0000:0001",
	}, "\n")
	res = Parse(build("root", true, sec{"ibstat", "absent", ""}, sec{"ib-sys", "0", sys}))
	q := rows(t, res, "ib.ports")
	if len(q) != 1 {
		t.Fatalf("sysfs %v", q)
	}
	for _, k := range []string{"port", "ca", "ca_type", "firmware", "node_guid", "port_guid", "state", "physical_state", "rate_gbps", "lid", "sm_lid", "link_layer"} {
		if q[0][k] != p[0][k] {
			t.Errorf("sysfs %s = %v, ibstat %v", k, q[0][k], p[0][k])
		}
	}

	// The driver package and the subnet manager, in the words of ofed_info and sminfo.
	res = Parse(build("root", true, sec{"ibstat", "0", ibstat}, sec{"ofed", "0", "MLNX_OFED_LINUX-5.8-1.1.2.1:\n"},
		sec{"sminfo", "0", "sminfo: sm lid 1 sm guid 0x0C42A10300000009, activity count 3862 priority 14 state 3 SMINFO_MASTER\n"}))
	checkContract(t, "fabric", res)
	if f := res.Facts; f["ib.ofed_version"] != "MLNX_OFED_LINUX-5.8-1.1.2.1" || f["ib.sm_guid"] != "0x0c42a10300000009" || f["ib.sm_lid"] != int64(1) || f["ib.sm_priority"] != int64(14) {
		t.Errorf("fabric %v", f)
	}
	// Without the tool it says so, and the run is still a whole one.
	res = Parse(build("root", true, sec{"ibstat", "0", ibstat}, sec{"sminfo", "absent", ""}))
	if res.Missing["ib.sm_guid"] != NotInstalled || res.Partial {
		t.Errorf("no sminfo: %v, partial %v", res.Missing, res.Partial)
	}
	// A machine whose adapter runs Ethernet has no fabric to say anything of.
	res = Parse(build("root", true, sec{"ibstat", "0", strings.ReplaceAll(ibstat, "layer: InfiniBand", "layer: Ethernet")}, sec{"sminfo", "1", "no port"}))
	if why := res.Missing["ib.sm_guid"]; why != Unsupported {
		t.Errorf("Ethernet only: %s", why)
	}
}

// TestProcessesBusybox works out busybox's CPU share and sizes.
func TestProcessesBusybox(t *testing.T) {
	// busybox writes elapsed time as minutes and seconds however long, and sizes past 99999 KiB
	// with a suffix.
	ps := "PID   USER     RSS  TIME  ELAPSED COMMAND\n" +
		"    1 root      1.2m  0:00 1560:00 /sbin/init\n" +
		"  210 app        52m  6:00  1:00:00 /usr/bin/app --serve\n" +
		"  300 root       900  0:00  0:01 ps -o pid,user,rss,time,etime,args\n"
	res := Parse(build("root", true, sec{"meminfo", "0", "MemTotal: 1048576 kB"}, sec{"ps-busybox", "0", ps}))
	l := rows(t, res, "processes.top")
	if len(l) != 2 || l[0]["command"] != "app" || l[0]["cpu_percent"] != 10.0 || l[0]["rss_bytes"] != int64(52<<20) ||
		l[0]["elapsed_seconds"] != int64(3600) || l[1]["elapsed_seconds"] != int64(93600) {
		t.Errorf("busybox %v", l)
	}
}

// TestCron reads crontab files: system ones name the user, the spool's are the user's own.
func TestCron(t *testing.T) {
	out := "==> /etc/crontab <==\nSHELL=/bin/sh\n# m h dom mon dow user command\n17 * * * * root cd / && run-parts --report /etc/cron.hourly\n\n" +
		"==> /etc/cron.d/backup <==\n@daily backup /usr/local/bin/backup --all\n\n" +
		"==> /var/spool/cron/crontabs/app <==\n*/10 * * * * /opt/app/tick\n"
	res := Parse(build("root", true, sec{"cron", "0", out}))
	l := rows(t, res, "cron.entries")
	if len(l) != 3 {
		t.Fatalf("cron %v", l)
	}
	if e := find(l, "source", "/etc/crontab"); e == nil || e["user"] != "root" || e["schedule"] != "17 * * * *" || e["command"] != "cd / && run-parts --report /etc/cron.hourly" {
		t.Errorf("crontab %v", e)
	}
	if e := find(l, "source", "/etc/cron.d/backup"); e == nil || e["user"] != "backup" || e["schedule"] != "@daily" {
		t.Errorf("cron.d %v", e)
	}
	if e := find(l, "source", "/var/spool/cron/crontabs/app"); e == nil || e["user"] != "app" || e["command"] != "/opt/app/tick" {
		t.Errorf("spool %v", e)
	}
}
