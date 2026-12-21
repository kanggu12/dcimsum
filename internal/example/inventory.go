package example

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What the machines are: the facts a full read gives beside the moving ones. The makers and
// models are as made up as the machines.

// mac is the hardware address of a port, in the range anyone may use locally (02:...).
func (m machine) mac(i int64) string {
	x := mix(m.seed, ofNet, 9000+i)
	return fmt.Sprintf("02:%02x:%02x:%02x:%02x:%02x", x&0xff, x>>8&0xff, x>>16&0xff, x>>24&0xff, x>>32&0xff)
}

func (m machine) serial(prefix string, i int64) string {
	return fmt.Sprintf("%s%08d", prefix, mix(m.seed, ofSerial, i)%100_000_000)
}

// hostname is what the machine calls itself, without and with the domain.
func (m machine) hostname() (short, full string) {
	short = m.name
	if m.name == otherName {
		// Put back in service from an old image, and nobody named it.
		short = "gpu-template"
	}
	return short, short + ".example.net"
}

func (m machine) seenSerial(d *model.Device) string {
	if m.name == otherSerial {
		return "EX009417"
	}
	return d.RecordedSerial
}

func (m machine) cpu() (name string, sockets int) {
	switch m.kind {
	case "switch":
		return "Example E4 4-Core Processor", 1
	case "storage":
		return "Example X5 32-Core Processor", 1
	case "gpu":
		return "Example X7 48-Core Processor", 2
	}
	return "Example X7 32-Core Processor", 2
}

func (w *World) sshInventory(m machine, d *model.Device, at time.Time, res *collect.Result) {
	f := res.Facts
	short, full := m.hostname()
	cpu, sockets := m.cpu()
	set := func(pairs ...any) {
		for i := 0; i+1 < len(pairs); i += 2 {
			f[pairs[i].(string)] = pairs[i+1]
		}
	}
	set("os.hostname", short, "os.fqdn", full,
		"os.name", "Ubuntu 24.04.3 LTS", "os.id", "ubuntu", "os.version", "24.04",
		"kernel.release", "6.8.0-79-generic", "kernel.arch", "x86_64",
		"system.manufacturer", d.RecordedManufacturer, "system.product", d.RecordedModel, "system.serial", m.seenSerial(d),
		"bios.vendor", "Example Firmware", "bios.version", "2.4.1", "bios.date", "03/14/2026",
		"cpu.vendor", "Example", "cpu.model", cpu, "cpu.sockets", sockets, "cpu.cores", m.cores, "cpu.threads", 2*m.cores, "cpu.max_mhz", 3800.0, "cpu.numa_nodes", sockets,
		"time.timezone", "Etc/UTC", "time.ntp_enabled", true, "time.stratum", 3, "time.reference", "ntp1.example.net",
		"security.apparmor", "enabled", "security.lsm", []any{"lockdown", "capability", "yama", "apparmor"},
	)
	if m.kind == "switch" {
		set("ssh.sudo", "none", "os.name", "Example NOS 4.2", "os.id", "example-nos", "os.version", "4.2", "kernel.release", "6.6.30-nos")
		for _, k := range []string{"memory.dimms", "storage.smart", "cron.entries", "config.files", "containers.running", "kernel.errors"} {
			res.Missing[k] = "needs_root"
		}
	} else {
		set("ssh.sudo", "sudo")
		m.parts(f, at)
	}
	m.software(f, at)
	w.ports(m, d, f, res)
}

// parts are the modules, disks and cards.
func (m machine) parts(f map[string]any, at time.Time) {
	slots, filled := 16, 16
	if m.kind == "storage" {
		filled = 8
	}
	if m.kind == "gpu" {
		slots, filled = 32, 16
	}
	each := m.memory / int64(filled)
	var dimms, disks, smart []any
	for i := range slots {
		slot := fmt.Sprintf("CPU%d_DIMM_%c1", i/(slots/2)+1, 'A'+i%(slots/2))
		r := row{"slot": slot, "locator": slot, "bank": "BANK " + strconv.Itoa(i), "size_bytes": int64(0), "type": "", "type_detail": "", "form_factor": "", "speed_mts": nil, "configured_speed_mts": nil,
			"manufacturer": "", "part_number": "", "serial": "", "rank": nil}
		if i%(slots/filled) == 0 {
			for k, v := range map[string]any{"size_bytes": each, "type": "DDR5", "type_detail": "Synchronous Registered", "form_factor": "DIMM", "speed_mts": 5600, "configured_speed_mts": 4800,
				"manufacturer": "Example Memory", "part_number": "EM5-" + strconv.Itoa(int(each/gib)) + "G", "serial": m.serial("EM", int64(i)), "rank": 2} {
				r[k] = v
			}
		}
		dimms = append(dimms, r)
	}
	f["memory.dimms"] = dimms
	f["memory.installed_bytes"], f["memory.max_bytes"] = m.memory, int64(4096*gib)
	f["memory.slots_total"], f["memory.slots_used"] = slots, filled
	for i, d := range m.disks() {
		if d.name == "sda" && m.raided() {
			// An array, which is no disk with a health of its own.
			disks = append(disks, row{"name": d.name, "model": "EN-R9 RAID", "serial": m.serial("ER", 1), "vendor": "Example", "revision": "5.27", "size_bytes": d.size, "rotational": false, "transport": "sas", "wwn": "", "hctl": "0:3:111:0"})
			continue
		}
		name, transport := "Example Flash F7", "nvme"
		if !d.flash {
			name, transport = "Example Drive D20", "sas"
		}
		disks = append(disks, row{"name": d.name, "model": name, "serial": m.serial("ED", int64(100+i)), "vendor": "", "revision": "1.07", "size_bytes": d.size, "rotational": !d.flash,
			"transport": transport, "wwn": "", "hctl": ""})
		hours := 6000 + int64(9000*unit(m.seed, ofDisk, int64(i))) + at.Unix()/3600%1000
		s := row{"name": d.name, "health": "ok", "temperature_c": int(31 + 12*m.busy(at) + 5*unit(m.seed, ofDisk, int64(70+i))), "wear_percent": nil, "reallocated": 0, "pending": 0, "media_errors": 0, "power_on_hours": hours}
		if d.flash {
			s["wear_percent"], s["reallocated"], s["pending"] = int(2+30*unit(m.seed, ofDisk, int64(90+i))), nil, nil
		}
		if m.name == dyingDisk && i == 1 {
			s["health"], s["media_errors"], s["wear_percent"] = "critical", 1184, 100
		}
		smart = append(smart, s)
	}
	f["storage.disks"], f["storage.smart"], f["storage.volumes"] = disks, smart, m.volumes(at)
	m.raid(f)
	if m.kind == "storage" {
		state, working, done := "ok", m.drives, any(nil)
		if m.name == rebuilding {
			// A new disk takes the place of one that failed: a day and a quarter of copying.
			state, working, done = "rebuilding", m.drives-1, round(float64(at.Unix()%108_000)/1080, 1)
		}
		members := make([]string, m.drives)
		for i := range members {
			members[i] = "sd" + string(rune('a'+i))
		}
		f["storage.arrays"] = []any{row{"name": "md0", "level": "raid6", "state": state, "disks": m.drives, "disks_working": working, "rebuild_percent": done, "members": strings.Join(members, " ")}}
	}
	card := func(slot, class, id, vendor, vendorID, name, driver string) row {
		return row{"slot": slot, "class": class, "class_id": id, "vendor": vendor, "vendor_id": vendorID, "device": name, "device_id": "0001", "subsystem_vendor": "", "subsystem_device": "", "revision": "", "driver": driver}
	}
	pci := []any{
		card("0000:01:00.0", "Non-Volatile memory controller", "0108", "Example Flash", "1d0f", "F7", "nvme"),
		card("0000:31:00.0", "Ethernet controller", "0200", "Example Networks", "1b4b", "EN-N25 25GbE", "exnic"),
		card("0000:31:00.1", "Ethernet controller", "0200", "Example Networks", "1b4b", "EN-N25 25GbE", "exnic"),
	}
	if m.raided() {
		pci = append(pci, card("0000:17:00.0", "RAID bus controller", "0104", "Example Networks", "1000", "EN-R9 8-port", "exraid"))
	}
	var gpus []any
	for i := range m.gpus {
		slot := fmt.Sprintf("0000:%02x:00.0", 0x41+i*0x10)
		pci = append(pci, card(slot, "3D controller", "0302", "Example Graphics", "10de", "EX-G80 80GB", "nvidia"))
		if m.name == lostGPU && i == 5 {
			// On the bus, and not in the driver's list.
			continue
		}
		gpus = append(gpus, row{"index": i, "name": "EX-G80 80GB", "uuid": m.gpuID(i), "serial": m.serial("EG", int64(200+i)), "pci_slot": slot, "memory_bytes": int64(gpuMemory), "driver_version": "580.95.05",
			"vbios_version": "96.00.89.00.01", "power_limit_watts": 700.0, "persistence_mode": "Enabled", "pcie_gen_max": 5, "pcie_width_max": 16})
	}
	f["pci.devices"] = pci
	if m.gpus > 0 {
		f["gpu.count"], f["gpu.driver_version"], f["gpu.devices"] = len(gpus), "580.95.05", gpus
		f["gpu.cuda_version"], f["gpu.cuda_toolkits"] = "13.0", []any{"12.8.93", "13.0.88"}
		var ib []any
		for i := range 2 {
			ca := "exib_" + strconv.Itoa(i)
			ib = append(ib, row{"port": ca + "/1", "ca": ca, "ca_type": "EN-I400", "firmware": "28.44.1036", "node_guid": fmt.Sprintf("0x%016x", mix(m.seed, ofNet, int64(800+i))), "port_guid": fmt.Sprintf("0x%016x", mix(m.seed, ofNet, int64(810+i))),
				"state": "Active", "physical_state": "LinkUp", "rate_gbps": 400.0, "lid": int(20 + mix(m.seed, ofNet, int64(820+i))%400), "sm_lid": 1, "link_layer": "InfiniBand"})
		}
		f["ib.ports"] = ib
		// One manager for the whole fabric, the same on every machine.
		f["ib.sm_guid"], f["ib.sm_lid"], f["ib.sm_priority"] = "0x00e0ec0300f2a5c2", 1, 14
	}
}

// volumes are the partitions of the disks, and what RAID and LVM make of them.
func (m machine) volumes(at time.Time) []any {
	out := []any{}
	add := func(name, kind string, size int64, fstype, label string, parents ...any) {
		r := row{"name": name, "parents": parents, "type": kind, "size_bytes": size, "fstype": fstype, "label": label, "mount": ""}
		if parents == nil {
			r["parents"] = []any{}
		}
		for _, x := range m.mounts(at) {
			if strings.TrimPrefix(strings.TrimPrefix(x.source, "/dev/"), "mapper/") == name {
				r["mount"] = x.path
			}
		}
		out = append(out, r)
	}
	disks := m.disks()
	add("nvme0n1p1", "part", 1_073_741_824, "vfat", "EFI", "nvme0n1")
	add("nvme0n1p2", "part", disks[0].size-1_076_887_552, "ext4", "", "nvme0n1")
	switch m.kind {
	case "storage":
		var members []any
		for _, d := range disks[2:] {
			members = append(members, d.name)
		}
		add("md0", "raid6", int64(m.drives-2)*disks[2].size, "xfs", "pool", members...)
		add("nvme1n1p1", "part", disks[1].size-2_097_152, "LVM2_member", "", "nvme1n1")
		add("meta-state", "lvm", 1_649_267_441_664, "ext4", "", "nvme1n1p1")
	case "compute", "gpu":
		add(disks[1].name, "disk", disks[1].size, "xfs", "scratch")
	}
	return out
}

// raid is what a machine's RAID controller says of itself, its array and the disks behind it.
func (m machine) raid(f map[string]any) {
	controllers, arrays, disks := []any{}, []any{}, []any{}
	if m.raided() {
		health, battery, state := "ok", "ok", "ok"
		if m.name == oldBattery {
			health, battery = "warning", "failed"
		} else {
			health, state = "warning", "degraded"
		}
		controllers = append(controllers, row{"name": "c0", "health": health, "battery": battery, "model": "EN-R9 8-port", "serial": m.serial("ER", 0), "firmware": "5.270.02", "pci_slot": "0000:17:00.0", "temperature_c": 52})
		arrays = append(arrays, row{"name": "c0/v239", "state": state, "level": "RAID 5", "label": "scratch", "device": "sda", "size_bytes": m.disks()[1].size, "disks": 4, "rebuild_percent": nil})
		for i := range 4 {
			d := row{"name": fmt.Sprintf("c0/252:%d", i), "health": "ok", "state": "online", "array": "c0/v239", "model": "Example Flash S4", "serial": m.serial("ES", int64(i)), "size_bytes": int64(1_919_816_826_880), "media": "ssd", "protocol": "SATA",
				"media_errors": 0, "temperature_c": 30 + i}
			if m.name == failedRAID && i == 2 {
				d["health"], d["state"], d["media_errors"] = "critical", "failed", 41
			}
			disks = append(disks, d)
		}
	}
	f["storage.raid_controllers"], f["storage.raid_arrays"], f["storage.raid_disks"] = controllers, arrays, disks
}

// certificates are those of what answers over TLS: the console of a file server. One is always
// replaced at the last moment, so that there is one about to run out whenever the example is
// looked at; the dates only move when it is replaced.
func (m machine) certificates(at time.Time) []any {
	if m.kind != "storage" {
		return []any{}
	}
	const day = 24 * time.Hour
	every, spare, life := 365*day, 60*day, 425*day
	if m.name == oldCert {
		every, spare, life = 12*day, 2*day, 90*day
	}
	until := at.Add(spare).Truncate(every).Add(every).UTC()
	host := m.name + ".example.net"
	return []any{row{"endpoint": "*:9443", "subject": host, "issuer": "Example Internal CA", "issued": until.Add(-life).Format(time.RFC3339), "expires": until.Format(time.RFC3339), "names": host}}
}

// software is what runs on the machine.
func (m machine) software(f map[string]any, at time.Time) {
	running := [][2]string{{"chrony.service", "NTP client and server"}, {"cron.service", "Regular background program processing"}, {"rsyslog.service", "System logging"}, {"ssh.service", "OpenBSD Secure Shell server"}, {"systemd-journald.service", "Journal Service"}}
	switch m.kind {
	case "compute", "gpu":
		running = append(running, [2]string{"munge.service", "MUNGE authentication service"}, [2]string{"node-exporter.service", "Metrics of this machine"})
		if m.name != deadService {
			running = append(running, [2]string{"slurmd.service", "Slurm node daemon"})
		}
	case "storage":
		running = append(running, [2]string{"nfs-server.service", "NFS server and services"}, [2]string{"mdmonitor.service", "MD array monitor"})
	case "switch":
		running = append(running[:0:0], running[0], running[3], [2]string{"lldpd.service", "LLDP daemon"}, [2]string{"switchd.service", "Switch daemon"})
	}
	services, failed := []any{}, []any{}
	for _, s := range running {
		services = append(services, row{"name": s[0], "description": s[1], "state": "running"})
	}
	if m.name == deadService {
		failed = append(failed, row{"name": "slurmd.service", "description": "Slurm node daemon", "state": "failed"})
	}
	f["services.running"], f["services.failed"] = services, failed

	listen := func(address string, port int, process string) row {
		return row{"endpoint": fmt.Sprintf("tcp %s:%d", address, port), "protocol": "tcp", "address": address, "port": port, "process": process, "pid": 900 + port%700}
	}
	ports := []any{listen("0.0.0.0", 22, "sshd"), listen("127.0.0.53", 53, "systemd-resolve")}
	switch m.kind {
	case "compute", "gpu":
		ports = append(ports, listen("0.0.0.0", 6818, "slurmd"), listen("0.0.0.0", 9100, "node_exporter"))
	case "storage":
		ports = append(ports, listen("0.0.0.0", 2049, "nfsd"), listen("127.0.0.1", 9633, "smartctl_exporter"), listen("0.0.0.0", 9443, "storage-console"))
	}
	f["ports.listening"] = ports
	f["tls.certificates"] = m.certificates(at)

	type process struct {
		pid              int
		user, name, args string
		cpu, mem         float64
	}
	var top []process
	busy, work := m.busy(at), m.work(at)
	switch {
	case m.kind == "storage":
		top = []process{{2114, "root", "nfsd", "nfsd", 100 * busy * 4, 0.1}, {1893, "root", "md0_raid6", "[md0_raid6]", 100 * busy * 2, 0}}
	case m.kind == "switch":
		top = []process{{811, "root", "switchd", "/usr/sbin/switchd -f /etc/switchd.conf", 11, 6.2}, {902, "root", "lldpd", "lldpd: monitor", 0.3, 0.4}}
	case m.kind == "gpu" && work > 0.1:
		top = []process{{48211, "user2", "python3", "python3 train.py --config run.yaml", 1450 * busy, 21.4}, {48377, "user2", "python3", "python3 train.py --config run.yaml", 610 * busy, 8.8}}
	case work > 0.1:
		top = []process{{30518, "user1", "solver", "solver --input case.dat --threads 64", 100 * busy * float64(m.cores), 100 * work * 0.4}}
	}
	top = append(top, process{1207, "root", "systemd-journal", "/usr/lib/systemd/systemd-journald", 0.2, 0.1}, process{1544, "root", "node_exporter", "/usr/bin/node_exporter", 0.1, 0.1})
	var procs []any
	for _, p := range top {
		procs = append(procs, row{"pid": p.pid, "user": p.user, "cpu_percent": round(p.cpu, 1), "mem_percent": round(p.mem, 1), "rss_bytes": int64(p.mem / 100 * float64(m.memory)),
			"elapsed_seconds": int64(2400 + at.Unix()%15_000), "command": p.name, "args": p.args})
	}
	f["processes.top"] = procs
	if m.kind == "switch" {
		return
	}
	f["containers.running"] = []any{}
	if m.kind == "gpu" && work > 0.1 {
		f["containers.running"] = []any{row{"name": "train-" + strconv.Itoa(int(mix(m.seed, ofJobs, 5)%900)+100), "image": "registry.example.net/ml/train:26.04", "runtime": "podman", "state": "Up 2 hours", "ports": ""}}
	}
	var errs []any
	if m.name == dyingDisk {
		t := at.Add(-19 * time.Minute).UTC().Format(time.RFC3339)
		errs = append(errs, row{"entry": t + " nvme1n1", "time": t, "message": "critical medium error, dev nvme1n1, sector 1893044224 op 0x0:(READ)"})
	}
	if m.name == lostGPU {
		t := at.Add(-3 * time.Hour).UTC().Format(time.RFC3339)
		errs = append(errs, row{"entry": t + " gpu", "time": t, "message": "NVRM: Xid (PCI:0000:91:00): 79, GPU has fallen off the bus."})
	}
	if errs == nil {
		errs = []any{}
	}
	f["kernel.errors"] = errs
	file := func(path, content string) row {
		return row{"path": path, "lines": strings.Count(content, "\n"), "content": content}
	}
	f["config.files"] = []any{
		file("/etc/fstab", "/dev/nvme0n1p2 / ext4 defaults 0 1\n/dev/nvme0n1p1 /boot/efi vfat umask=0077 0 1\n"),
		file("/etc/hosts", "127.0.0.1 localhost\n"),
		file("/etc/ssh/sshd_config", "PermitRootLogin no\nPasswordAuthentication no\nX11Forwarding no\n"),
	}
	f["cron.entries"] = []any{row{"entry": "/etc/cron.d/backup 15 2 * * * root /usr/local/bin/backup", "source": "/etc/cron.d/backup", "user": "root", "schedule": "15 2 * * *", "command": "/usr/local/bin/backup"}}
}

// ports are the machine's network ports, its addresses, and what LLDP says is at the other end
// of each cable.
func (w *World) ports(m machine, d *model.Device, f map[string]any, res *collect.Result) {
	var list, routes, seen []any
	port := func(i int, name, state, kind string, speed any, addresses []any) {
		list = append(list, row{"name": name, "mac": m.mac(int64(i)), "permanent_mac": "", "mtu": 9000, "state": state, "speed_mbps": speed, "duplex": "full", "driver": "exnic", "kind": kind, "master": "", "pci_slot": "", "addresses": addresses})
	}
	neighbor := func(name string, to end) {
		other := w.kinds[to.device]
		if m.name == wrongCable {
			// Plugged into the port beside the one on record.
			to.port = "Ethernet15"
		}
		descr := ""
		if other.kind != "switch" {
			descr = "server"
		}
		seen = append(seen, row{"local_port": name, "protocol": "LLDP", "chassis_id": other.mac(0), "system_name": to.device, "system_description": descr, "port_id": to.port, "port_description": "", "mgmt_address": ""})
		res.Neighbors = append(res.Neighbors, model.ObservedNeighbor{LocalPort: name, ChassisID: other.mac(0), SystemName: to.device, PortID: to.port})
	}
	if m.kind == "switch" {
		n, speed := 48, 25_000
		switch {
		case strings.Contains(d.RecordedModel, "6400"):
			n, speed = 32, 100_000
		case strings.Contains(d.RecordedModel, "2400"):
			n, speed = 24, 1000
		}
		at := func(i int, s int) {
			name := "Ethernet" + strconv.Itoa(i)
			to, wired := w.peers[m.name][name]
			// A machine that is off keeps the link of its ports on standby power, as servers do
			// for waking over the network; nothing of it is learned on them (switchInventory).
			if !wired && (m.name != managementSwitch || w.behind[name] == nil) || w.down(m, name) {
				port(i, name, "down", "physical", nil, []any{})
				return
			}
			port(i, name, "up", "physical", s, []any{})
			// What is plugged in one port over is not in this one.
			if _, quiet := unrecorded[to]; wired && !quiet && to.device != wrongCable {
				neighbor(name, to)
			}
		}
		for i := 1; i <= n; i++ {
			at(i, speed)
		}
		if n == 48 {
			at(49, 100_000)
			at(50, 100_000)
		}
	} else {
		address := []any{}
		if ip := text(d.HostIP); ip != "" {
			address = append(address, ip+"/24")
			res.Addresses = append(res.Addresses, model.ObservedAddress{Interface: "eth0", Address: ip, MAC: m.mac(0)})
		}
		state, speed := "up", any(25_000)
		if m.name == deadPort {
			state, speed = "down", nil
		}
		port(0, "eth0", state, "physical", speed, address)
		port(1, "eth1", "up", "physical", 1000, []any{})
		if to, ok := w.peers[m.name]["eth0"]; ok && state == "up" && unrecorded[end{m.name, "eth0"}] != to {
			neighbor("eth0", to)
		}
		routes = append(routes, row{"route": "default via 198.51.100.1 dev eth0", "destination": "default", "gateway": "198.51.100.1", "interface": "eth0", "kind": "unicast", "metric": 100})
	}
	if m.gpus > 0 {
		// The InfiniBand switch at the top of the rack, two ports for each machine in it. It is on no
		// record: the first cable to it waits to be recorded with the switch.
		rack := "ib-a07"
		at, _ := strconv.Atoi(strings.TrimPrefix(m.name, "gpu"))
		if at--; at >= 4 {
			rack, at = "ib-a08", at-4
		}
		guid := fmt.Sprintf("0x%016x", mix(seedOf(rack), ofNet, 800))
		var nodes []any
		for i := range 2 {
			port := fmt.Sprintf("exib_%d/1", i)
			nodes = append(nodes, row{"local_port": port, "system_name": rack, "port_id": strconv.Itoa(2*at + i + 1), "node_type": "switch", "node_guid": guid, "description": rack + ":EN-Q9700"})
			res.IBNeighbors = append(res.IBNeighbors, model.ObservedNeighbor{LocalPort: port, ChassisID: guid, SystemName: rack, PortID: strconv.Itoa(2*at + i + 1)})
		}
		f["ib.neighbors"] = nodes
	}
	if seen == nil {
		seen = []any{}
	}
	if routes == nil {
		routes = []any{}
	}
	f["net.interfaces"], f["net.routes"], f["lldp.neighbors"] = list, routes, seen
}

func (w *World) bmcInventory(m machine, d *model.Device, at time.Time, res *collect.Result) {
	f := res.Facts
	cpu, sockets := m.cpu()
	for k, v := range map[string]any{
		"bmc.vendor": "Example Systems", "bmc.model": "EX-BMC 6", "bmc.firmware": "1.21.4", "bmc.mac": m.mac(99), "bmc.ip": text(d.BMCAddress), "bmc.redfish_version": "1.18.0", "bmc.graphical_console": "KVMIP",
		"bmc.system.manufacturer": d.RecordedManufacturer, "bmc.system.model": d.RecordedModel, "bmc.system.serial": m.seenSerial(d), "bmc.bios.version": "2.4.1",
		"bmc.cpu_model": cpu, "bmc.cpu_count": sockets, "bmc.cpu_cores": m.cores, "bmc.memory_total_bytes": m.memory,
	} {
		f[k] = v
	}
	link := "up"
	if m.name == deadPort || m.off() {
		link = "down"
	}
	f["bmc.nics"] = []any{
		row{"name": "NIC1", "mac": m.mac(0), "speed_mbps": 25_000, "link": link},
		row{"name": "NIC2", "mac": m.mac(1), "speed_mbps": 1000, "link": "up"},
	}
	var drives []any
	for i, x := range m.disks() {
		if x.name == "sda" && m.raided() {
			// The BMC sees the disks behind the controller, and not what it makes of them.
			for n := range 4 {
				health := "ok"
				if m.name == failedRAID && n == 2 {
					health = "critical"
				}
				drives = append(drives, row{"name": fmt.Sprintf("Bay %d", n+1), "model": "Example Flash S4", "serial": m.serial("ES", int64(n)), "capacity_bytes": int64(1_919_816_826_880), "media": "ssd", "protocol": "SATA", "health": health})
			}
			continue
		}
		name, media, protocol := "Example Flash F7", "ssd", "NVMe"
		if !x.flash {
			name, media, protocol = "Example Drive D20", "hdd", "SAS"
		}
		health := "ok"
		if m.name == dyingDisk && i == 1 {
			health = "critical"
		}
		drives = append(drives, row{"name": fmt.Sprintf("Bay %d", i), "model": name, "serial": m.serial("ED", int64(100+i)), "capacity_bytes": x.size, "media": media, "protocol": protocol, "health": health})
	}
	f["bmc.drives"] = drives
	entry := func(id string, ago time.Duration, severity, message, from string) row {
		// By the hour, so that a reading a minute later gives the same log.
		return row{"id": id, "time": at.Add(-ago).Truncate(time.Hour).UTC().Format(time.RFC3339), "severity": severity, "message": message, "sensor": from}
	}
	log := []any{}
	switch m.name {
	case deadPSU:
		log = append(log, entry("12", 26*time.Hour, "critical", "Power supply PSU2 failed", "PSU2 Status"))
	case dyingDisk:
		log = append(log, entry("19", 31*time.Hour, "critical", "Drive in Bay 1 reports a failure", "Bay 1"))
	case failedRAID:
		log = append(log, entry("16", 6*time.Hour, "critical", "Drive in Bay 3 reports a failure", "Bay 3"))
	case recordedBad:
		log = append(log, entry("23", 70*time.Hour, "critical", "System board fault, power removed", "System Board"))
	case warmInlet:
		log = append(log, entry("9", 5*time.Hour, "warning", "Inlet temperature is above its usual range", "Inlet Temp"))
	}
	log = append(log, entry("2", at.Sub(m.booted(at)), "info", "System started", ""), entry("1", at.Sub(m.booted(at))+9*time.Minute, "info", "Power on", ""))
	f["bmc.sel"] = log
}
