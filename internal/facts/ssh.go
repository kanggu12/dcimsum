package facts

// The facts collection reads over SSH, beside the few in core.go that the lists use. The parsers
// in collect/parse may report only these keys, with these types, and a table row has exactly the
// columns given here (a test checks both).
func init() {
	// col is a column, to keep the tables below short.
	col := func(key string, t Type, unit string) Column { return Column{Key: key, Type: t, Unit: unit} }
	str := func(key string) Column { return col(key, String, "") }
	num := func(key string) Column { return col(key, Integer, "") }
	// moving is a column that is another number on every run.
	moving := func(key string, t Type, unit string) Column {
		return Column{Key: key, Type: t, Unit: unit, Volatile: true}
	}

	register(
		// What the probe could do as root: "root" when it signed in as root, "sudo" when sudo
		// worked, "refused" when sudo was set up for the credential and the device refused it,
		// "none" when the credential has no sudo. A page shows why root facts are missing.
		Fact{Key: "ssh.sudo", Type: String, Source: "ssh", Group: "system"},
		// Commands that a read started and that the kernel has not let go of: what they ask does not answer.
		Fact{Key: "system.stuck", Type: List, Source: "ssh", Group: "system"},

		// The machine, as its firmware tables say. Serial numbers and the UUID are only readable
		// by root on most systems.
		Fact{Key: "system.version", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "system.uuid", Type: String, Source: "ssh", Group: "system", Root: true},
		Fact{Key: "system.sku", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "system.family", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "baseboard.manufacturer", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "baseboard.product", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "baseboard.version", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "baseboard.serial", Type: String, Source: "ssh", Group: "system", Root: true},
		Fact{Key: "chassis.type", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "chassis.manufacturer", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "chassis.serial", Type: String, Source: "ssh", Group: "system", Root: true},
		Fact{Key: "chassis.asset_tag", Type: String, Source: "ssh", Group: "system"},
		// The BMC as the machine sees it from inside, to hold against the one recorded and to find one that is not.
		Fact{Key: "system.bmc_ip", Type: String, Source: "ssh", Group: "system", Root: true},
		Fact{Key: "system.bmc_mac", Type: String, Source: "ssh", Group: "system", Root: true},
		Fact{Key: "system.bmc_firmware", Type: String, Source: "ssh", Group: "system"},
		// What its firmware tells the kernel that it draws.
		Fact{Key: "system.power_watts", Type: Number, Unit: "watts", Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "bios.vendor", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "bios.version", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "bios.date", Type: String, Source: "ssh", Group: "system"},

		// How long it has run and how busy it is. These move on every run: the latest is kept,
		// not a history of every reading.
		Fact{Key: "uptime.seconds", Type: Integer, Unit: "seconds", Source: "ssh", Group: "system", SNMP: true, Volatile: true},
		Fact{Key: "load.avg_1m", Type: Number, Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "load.avg_5m", Type: Number, Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "load.avg_15m", Type: Number, Source: "ssh", Group: "system", Volatile: true},
		// The share of the processors' time that went to work, and to waiting for disks, since
		// the run before.
		Fact{Key: "cpu.busy_percent", Type: Number, Unit: "percent", Source: "ssh", Group: "cpu", Volatile: true},
		Fact{Key: "cpu.iowait_percent", Type: Number, Unit: "percent", Source: "ssh", Group: "cpu", Volatile: true},
		// The hottest of the processors' own sensors, from the operating system.
		Fact{Key: "cpu.temperature_c", Type: Number, Unit: "celsius", Source: "ssh", Group: "cpu", Volatile: true},
		// How much of the time something waited for a processor, for memory or for a disk.
		Fact{Key: "pressure.cpu_percent", Type: Number, Unit: "percent", Source: "ssh", Group: "cpu", Volatile: true},
		Fact{Key: "pressure.memory_percent", Type: Number, Unit: "percent", Source: "ssh", Group: "memory", Volatile: true},
		Fact{Key: "pressure.io_percent", Type: Number, Unit: "percent", Source: "ssh", Group: "storage", Volatile: true},
		// How often each processor was slowed down for its heat since the machine started, and since the read before.
		Fact{Key: "cpu.throttling", Type: Table, Source: "ssh", Group: "cpu", Identity: "package", Columns: []Column{
			str("package"), moving("times", Integer, ""), moving("new_times", Integer, ""),
		}},

		// Time keeping: a clock that drifts breaks logs, Kerberos and TLS long before anyone
		// looks at it.
		Fact{Key: "time.synchronized", Type: Bool, Source: "ssh", Group: "system"},
		Fact{Key: "time.ntp_enabled", Type: Bool, Source: "ssh", Group: "system"},
		Fact{Key: "time.timezone", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "time.reference", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "time.stratum", Type: Integer, Source: "ssh", Group: "system"},
		Fact{Key: "time.offset_seconds", Type: Number, Unit: "seconds", Source: "ssh", Group: "system", Volatile: true},

		// Every PCI function, the way lspci names it: the place to find a card that a page
		// has no table for.
		Fact{Key: "pci.devices", Type: Table, Source: "ssh", Group: "system", Identity: "slot", Columns: []Column{
			str("slot"), str("class"), str("class_id"), str("vendor"), str("vendor_id"), str("device"), str("device_id"),
			str("subsystem_vendor"), str("subsystem_device"), str("revision"), str("driver"),
		}},
		// How many lanes the link of each has and could have in its slot, and its speed, which falls while it rests.
		Fact{Key: "pci.links", Type: Table, Source: "ssh", Group: "system", Identity: "slot", Columns: []Column{
			str("slot"), num("width"), num("width_max"), moving("speed", String, ""), str("speed_max"),
		}},

		// The operating system.
		// The PCI devices whose link had errors since the machine started.
		Fact{Key: "pci.errors", Type: Table, Source: "ssh", Group: "system", Identity: "slot", Columns: []Column{
			str("slot"), moving("corrected", Integer, ""), num("nonfatal"), num("fatal"), moving("new_corrected", Integer, ""), moving("new_uncorrected", Integer, ""),
		}},

		Fact{Key: "os.id", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "os.version", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "kernel.release", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "kernel.version", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "kernel.arch", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "kernel.cmdline", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "security.selinux", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "security.apparmor", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "security.lsm", Type: List, Source: "ssh", Group: "software"},
		Fact{Key: "services.running", Type: Table, Source: "ssh", Group: "software", Identity: "name", Columns: []Column{
			str("name"), str("description"), str("state"),
		}},
		// Services that should run and do not.
		Fact{Key: "services.failed", Type: Table, Source: "ssh", Group: "software", Identity: "name", Columns: []Column{
			str("name"), str("description"), str("state"),
		}},
		// Containers under docker, podman or a Kubernetes runtime. state is the tool's own words
		// ("Up 3 hours"), so it moves.
		Fact{Key: "containers.running", Type: Table, Source: "ssh", Group: "software", Root: true, Identity: "name", Columns: []Column{
			str("name"), str("image"), str("runtime"), moving("state", String, ""), str("ports"),
		}},
		// The newest errors the kernel logged since the machine started. A message can name
		// files and people.
		Fact{Key: "kernel.errors", Type: Table, Source: "ssh", Group: "software", Root: true, Identity: "entry", Volatile: true, Columns: []Column{
			{Key: "entry", Type: String, Private: true}, str("time"), {Key: "message", Type: String, Private: true},
		}},
		// Settings files and the firewall's rules, for noticing that one changed. What looks like
		// a password in them is hidden before they are kept.
		Fact{Key: "config.files", Type: Table, Source: "ssh", Group: "software", Root: true, Identity: "path", Columns: []Column{
			str("path"), num("lines"), {Key: "content", Type: String, Private: true},
		}},
		// Who is signed in, from where and since when: what to know before a restart. Who and from
		// where is for those who may give one. session is logind's number, or the terminal.
		Fact{Key: "sessions.signed_in", Type: Table, Source: "ssh", Group: "software", Identity: "session", Volatile: true, Columns: []Column{
			str("session"), {Key: "user", Type: String, Private: true}, str("terminal"), {Key: "from", Type: String, Private: true}, str("since"), str("service"),
		}},
		// The processes that use the most CPU and the most memory, the two lists merged. The
		// earlier tool dropped this list to save time and its pages went blank; it stays.
		// It is a moment's picture, so it keeps no history.
		Fact{Key: "processes.top", Type: Table, Source: "ssh", Group: "software", Identity: "pid", Volatile: true, Columns: []Column{
			num("pid"), str("user"), col("cpu_percent", Number, "percent"), col("mem_percent", Number, "percent"),
			col("rss_bytes", Integer, "bytes"), col("elapsed_seconds", Integer, "seconds"), str("command"),
			// A command line can carry a password; the command name above does not.
			{Key: "args", Type: String, Private: true},
		}},
		// endpoint is "tcp 0.0.0.0:22": protocol, address and port are only unique together.
		Fact{Key: "ports.listening", Type: Table, Source: "ssh", Group: "software", Identity: "endpoint", Columns: []Column{
			// A restarted service has a new pid; that alone is not a change worth a history entry.
			str("endpoint"), str("protocol"), str("address"), num("port"), str("process"), {Key: "pid", Type: Integer, Volatile: true},
		}},
		// Certificates of the services that answer over TLS here. endpoint is the address and the
		// port, "*:443" where it answers on every address.
		Fact{Key: "tls.certificates", Type: Table, Source: "ssh", Group: "software", Identity: "endpoint", Columns: []Column{
			str("endpoint"), str("subject"), str("issuer"), str("issued"), str("expires"), str("names"),
		}},
		// entry is the file and the line as written: nothing shorter tells two entries apart.
		// The line and its command can carry a password; where, whose and when do not.
		Fact{Key: "cron.entries", Type: Table, Source: "ssh", Group: "software", Root: true, Identity: "entry", Columns: []Column{
			{Key: "entry", Type: String, Private: true}, str("source"), str("user"), str("schedule"), {Key: "command", Type: String, Private: true},
		}},

		// Processors.
		Fact{Key: "cpu.vendor", Type: String, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.sockets", Type: Integer, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.cores", Type: Integer, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.threads", Type: Integer, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.max_mhz", Type: Number, Unit: "mhz", Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.numa_nodes", Type: Integer, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.hypervisor", Type: String, Source: "ssh", Group: "cpu"},
		Fact{Key: "cpu.packages", Type: Table, Source: "ssh", Group: "cpu", Root: true, Identity: "socket", Columns: []Column{
			str("socket"), str("manufacturer"), str("model"), num("cores"), num("threads"),
			col("speed_mhz", Integer, "mhz"), col("max_speed_mhz", Integer, "mhz"), str("status"),
		}},

		// Memory. memory.total_bytes (core.go) is what the kernel can use; installed_bytes is
		// the sum of the modules, which is what was bought and what the BMC says.
		Fact{Key: "memory.swap_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory"},
		// In use is what a new program could not have: caches the kernel would give back do not
		// count.
		Fact{Key: "memory.used_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory", Volatile: true},
		Fact{Key: "memory.swap_used_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory", Volatile: true},
		Fact{Key: "memory.installed_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory", Root: true},
		// What the memory controllers counted of each module. Of the errors that were corrected the history keeps
		// nothing, as they come by the hour; one that was not is worth a line in it.
		Fact{Key: "memory.errors", Type: Table, Source: "ssh", Group: "memory", Identity: "module", Columns: []Column{
			str("module"), moving("corrected", Integer, ""), num("uncorrected"), moving("new_corrected", Integer, ""), moving("new_uncorrected", Integer, ""),
		}},
		Fact{Key: "memory.new_oom_kills", Type: Integer, Source: "ssh", Group: "memory", Volatile: true},
		Fact{Key: "memory.max_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory", Root: true},
		Fact{Key: "memory.slots_total", Type: Integer, Source: "ssh", Group: "memory", Root: true},
		Fact{Key: "memory.slots_used", Type: Integer, Source: "ssh", Group: "memory", Root: true},
		// Every slot, empty ones with size 0, so that a page can show where a module is missing.
		// slot is the locator, with the bank in front when two slots share a locator. Speeds
		// are in MT/s, as dmidecode prints them now.
		Fact{Key: "memory.dimms", Type: Table, Source: "ssh", Group: "memory", Root: true, Identity: "slot", Columns: []Column{
			str("slot"), str("locator"), str("bank"), col("size_bytes", Integer, "bytes"), str("type"), str("type_detail"),
			str("form_factor"), num("speed_mts"), num("configured_speed_mts"), str("manufacturer"), str("part_number"),
			str("serial"), num("rank"),
		}},

		// Storage.
		Fact{Key: "storage.disks", Type: Table, Source: "ssh", Group: "storage", Identity: "name", Columns: []Column{
			str("name"), str("model"), str("serial"), str("vendor"), str("revision"), col("size_bytes", Integer, "bytes"),
			col("rotational", Bool, ""), str("transport"), str("wwn"), str("hctl"),
		}},
		// What is on the disks: partitions, software RAID, LVM, encryption and file systems, each
		// with the names of what it is on, so that the rows make a tree under each disk. A mount is
		// in the history as a file system already.
		Fact{Key: "storage.volumes", Type: Table, Source: "ssh", Group: "storage", Identity: "name", Columns: []Column{
			str("name"), col("parents", List, ""), str("type"), col("size_bytes", Integer, "bytes"), str("fstype"), str("label"), moving("mount", String, ""),
		}},
		Fact{Key: "storage.filesystems", Type: Table, Source: "ssh", Group: "storage", Identity: "mount", Columns: []Column{
			// Used and free space move all the time; a new mount or a grown filesystem is the change.
			str("mount"), str("source"), str("fstype"), col("size_bytes", Integer, "bytes"),
			{Key: "used_bytes", Type: Integer, Unit: "bytes", Volatile: true}, {Key: "available_bytes", Type: Integer, Unit: "bytes", Volatile: true},
		}},

		// The mounts whose server does not answer: every program that touches one waits until it does.
		Fact{Key: "storage.hung_mounts", Type: List, Source: "ssh", Group: "storage"},

		// What each disk says of its own health (SMART): ok or critical, how worn an SSD is, and
		// the counts that go up before a disk fails.
		Fact{Key: "storage.smart", Type: Table, Source: "ssh", Group: "storage", Root: true, Identity: "name", Columns: []Column{
			str("name"), str("health"), moving("temperature_c", Integer, "celsius"), moving("wear_percent", Integer, "percent"),
			num("reallocated"), num("pending"), num("media_errors"), moving("power_on_hours", Integer, "hours"),
		}},
		// Hardware RAID, as the controller maker's own tool tells it. name is the controller as the
		// tool names it (c0, slot0), with the array or the place of the disk behind it. battery is
		// what keeps the write cache when the power goes, a battery or a capacitor: ok, charging,
		// degraded or failed, empty without one.
		Fact{Key: "storage.raid_controllers", Type: Table, Source: "ssh", Group: "storage", Root: true, Identity: "name", Columns: []Column{
			str("name"), str("health"), str("battery"), str("model"), str("serial"), str("firmware"), str("pci_slot"), moving("temperature_c", Integer, "celsius"),
		}},
		// state of an array is ok, degraded, rebuilding or failed; device is the operating system's
		// name for it.
		Fact{Key: "storage.raid_arrays", Type: Table, Source: "ssh", Group: "storage", Root: true, Identity: "name", Columns: []Column{
			str("name"), str("state"), str("level"), str("label"), str("device"), col("size_bytes", Integer, "bytes"), num("disks"), moving("rebuild_percent", Number, "percent"),
		}},
		// The disks behind a controller. state is what the disk does there: online, spare, unused,
		// rebuilding, copying, offline, failed, or jbod for one the operating system has as it is.
		Fact{Key: "storage.raid_disks", Type: Table, Source: "ssh", Group: "storage", Root: true, Identity: "name", Columns: []Column{
			str("name"), str("health"), str("state"), str("array"), str("model"), str("serial"), col("size_bytes", Integer, "bytes"), str("media"), str("protocol"),
			num("media_errors"), moving("temperature_c", Integer, "celsius"),
		}},
		// Software RAID. state is ok, degraded, rebuilding or inactive.
		Fact{Key: "storage.arrays", Type: Table, Source: "ssh", Group: "storage", Identity: "name", Columns: []Column{
			str("name"), str("level"), str("state"), num("disks"), num("disks_working"), moving("rebuild_percent", Number, "percent"), str("members"),
		}},
		// How busy each disk was since the run before.
		Fact{Key: "storage.io", Type: Table, Source: "ssh", Group: "storage", Identity: "name", Volatile: true, Columns: []Column{
			str("name"), col("read_bytes_per_sec", Number, "bytes_per_sec"), col("write_bytes_per_sec", Number, "bytes_per_sec"), col("busy_percent", Number, "percent"),
		}},

		// Network.
		Fact{Key: "net.interfaces", Type: Table, Source: "ssh", Group: "network", SNMP: true, Identity: "name", Columns: []Column{
			str("name"), str("mac"), str("permanent_mac"), num("mtu"), str("state"), col("speed_mbps", Integer, "mbps"),
			str("duplex"), str("driver"), str("kind"), str("master"), str("pci_slot"), col("addresses", List, ""),
		}},
		// What went through each port since the run before, and the errors counted since the
		// machine started. Ports of containers and virtual machines are left out.
		Fact{Key: "net.traffic", Type: Table, Source: "ssh", Group: "network", SNMP: true, Identity: "name", Volatile: true, Columns: []Column{
			str("name"), col("rx_bytes_per_sec", Number, "bytes_per_sec"), col("tx_bytes_per_sec", Number, "bytes_per_sec"),
			num("rx_errors"), num("tx_errors"), num("rx_dropped"), num("tx_dropped"),
			// How many of both ways were counted since the run before.
			num("new_errors"), num("new_dropped"),
		}},
		Fact{Key: "net.routes", Type: Table, Source: "ssh", Group: "network", Identity: "route", Columns: []Column{
			str("route"), str("destination"), str("gateway"), str("interface"), str("kind"), num("metric"),
		}},
		Fact{Key: "lldp.neighbors", Type: Table, Source: "ssh", Group: "network", SNMP: true, Identity: "local_port", Columns: []Column{
			str("local_port"), str("protocol"), str("chassis_id"), str("system_name"), str("system_description"),
			str("port_id"), str("port_description"), str("mgmt_address"),
		}},

		// GPUs, as nvidia-smi says.
		Fact{Key: "gpu.count", Type: Integer, Source: "ssh", Group: "gpu"},
		Fact{Key: "gpu.driver_version", Type: String, Source: "ssh", Group: "gpu"},
		// The newest CUDA the driver runs programs of, and the toolkits installed beside it: the
		// two differ, and a program needs the one it was built with to be no newer than the first.
		Fact{Key: "gpu.cuda_version", Type: String, Source: "ssh", Group: "gpu"},
		Fact{Key: "gpu.cuda_toolkits", Type: List, Source: "ssh", Group: "gpu"},
		Fact{Key: "gpu.devices", Type: Table, Source: "ssh", Group: "gpu", Identity: "uuid", Columns: []Column{
			num("index"), str("name"), str("uuid"), str("serial"), str("pci_slot"), col("memory_bytes", Integer, "bytes"),
			str("driver_version"), str("vbios_version"), col("power_limit_watts", Number, "watts"), str("persistence_mode"),
			num("pcie_gen_max"), num("pcie_width_max"),
		}},
		// What each GPU is doing. pcie_width under its highest is a card that is not seated well
		// or a lane that failed; a card lowers pcie_gen by itself when it is idle.
		Fact{Key: "gpu.state", Type: Table, Source: "ssh", Group: "gpu", Identity: "uuid", Volatile: true, Columns: []Column{
			num("index"), str("uuid"), str("name"), col("busy_percent", Number, "percent"), col("memory_used_bytes", Integer, "bytes"),
			col("memory_total_bytes", Integer, "bytes"), col("temperature_c", Number, "celsius"), col("power_watts", Number, "watts"),
			num("pcie_gen"), num("pcie_width"), num("pcie_width_max"), num("ecc_errors"),
			// The most it may draw, the clock of its processors now and the highest there is, and what
			// holds the clock under what it was asked for: power (its limit), heat, hardware (a brake
			// from outside, as a power supply pulls), sync (kept as slow as the slowest of its group) or
			// setting (somebody set it). A card that does not say has a clock of 0.
			col("power_limit_watts", Number, "watts"), col("clock_mhz", Integer, "mhz"), col("clock_max_mhz", Integer, "mhz"), col("limited_by", List, ""),
		}},

		// The vendor's driver package, and the subnet manager that runs the fabric: another one
		// taking over is a change worth seeing.
		Fact{Key: "ib.ofed_version", Type: String, Source: "ssh", Group: "infiniband"},
		Fact{Key: "ib.sm_guid", Type: String, Source: "ssh", Group: "infiniband"},
		Fact{Key: "ib.sm_lid", Type: Integer, Source: "ssh", Group: "infiniband"},
		Fact{Key: "ib.sm_priority", Type: Integer, Source: "ssh", Group: "infiniband"},
		// InfiniBand ports: port is "mlx5_0/1", the adapter and the port number.
		Fact{Key: "ib.ports", Type: Table, Source: "ssh", Group: "infiniband", Identity: "port", Columns: []Column{
			str("port"), str("ca"), str("ca_type"), str("firmware"), str("node_guid"), str("port_guid"), str("state"),
			str("physical_state"), col("rate_gbps", Number, ""), num("lid"), num("sm_lid"), str("link_layer"),
		}},
		// What is at the other end of each InfiniBand port's cable, as it answers there. node_type is
		// switch, adapter or router; system_name is the node's GUID for a switch with no name.
		Fact{Key: "ib.neighbors", Type: Table, Source: "ssh", Group: "infiniband", Root: true, Identity: "local_port", Columns: []Column{
			str("local_port"), str("system_name"), str("port_id"), str("node_type"), str("node_guid"), str("description"),
		}},
	)
}
