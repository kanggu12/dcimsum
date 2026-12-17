package facts

// The facts collection reads over SSH, beside the few in core.go that the lists use. The parsers
// in collect/parse may report only these keys, with these types, and a table row has exactly the
// columns given here (a test checks both).
func init() {
	// col is a column, to keep the tables below short.
	col := func(key string, t Type, unit string) Column { return Column{Key: key, Type: t, Unit: unit} }
	str := func(key string) Column { return col(key, String, "") }
	num := func(key string) Column { return col(key, Integer, "") }

	register(
		// What the probe could do as root: "root" when it signed in as root, "sudo" when sudo
		// worked, "refused" when sudo was set up for the credential and the device refused it,
		// "none" when the credential has no sudo. A page shows why root facts are missing.
		Fact{Key: "ssh.sudo", Type: String, Source: "ssh", Group: "system"},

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
		Fact{Key: "bios.vendor", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "bios.version", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "bios.date", Type: String, Source: "ssh", Group: "system"},

		// How long it has run and how busy it is. These move on every run: the latest is kept,
		// not a history of every reading.
		Fact{Key: "uptime.seconds", Type: Integer, Unit: "seconds", Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "load.avg_1m", Type: Number, Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "load.avg_5m", Type: Number, Source: "ssh", Group: "system", Volatile: true},
		Fact{Key: "load.avg_15m", Type: Number, Source: "ssh", Group: "system", Volatile: true},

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

		// The operating system.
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
		Fact{Key: "memory.installed_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory", Root: true},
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
		Fact{Key: "storage.filesystems", Type: Table, Source: "ssh", Group: "storage", Identity: "mount", Columns: []Column{
			// Used and free space move all the time; a new mount or a grown filesystem is the change.
			str("mount"), str("source"), str("fstype"), col("size_bytes", Integer, "bytes"),
			{Key: "used_bytes", Type: Integer, Unit: "bytes", Volatile: true}, {Key: "available_bytes", Type: Integer, Unit: "bytes", Volatile: true},
		}},

		// Network.
		Fact{Key: "net.interfaces", Type: Table, Source: "ssh", Group: "network", Identity: "name", Columns: []Column{
			str("name"), str("mac"), str("permanent_mac"), num("mtu"), str("state"), col("speed_mbps", Integer, "mbps"),
			str("duplex"), str("driver"), str("kind"), str("master"), str("pci_slot"), col("addresses", List, ""),
		}},
		Fact{Key: "lldp.neighbors", Type: Table, Source: "ssh", Group: "network", Identity: "local_port", Columns: []Column{
			str("local_port"), str("protocol"), str("chassis_id"), str("system_name"), str("system_description"),
			str("port_id"), str("port_description"), str("mgmt_address"),
		}},

		// GPUs, as nvidia-smi says.
		Fact{Key: "gpu.count", Type: Integer, Source: "ssh", Group: "gpu"},
		Fact{Key: "gpu.driver_version", Type: String, Source: "ssh", Group: "gpu"},
		Fact{Key: "gpu.devices", Type: Table, Source: "ssh", Group: "gpu", Identity: "uuid", Columns: []Column{
			num("index"), str("name"), str("uuid"), str("serial"), str("pci_slot"), col("memory_bytes", Integer, "bytes"),
			str("driver_version"), str("vbios_version"), col("power_limit_watts", Number, "watts"), str("persistence_mode"),
		}},

		// InfiniBand ports: port is "mlx5_0/1", the adapter and the port number.
		Fact{Key: "ib.ports", Type: Table, Source: "ssh", Group: "infiniband", Identity: "port", Columns: []Column{
			str("port"), str("ca"), str("ca_type"), str("firmware"), str("node_guid"), str("port_guid"), str("state"),
			str("physical_state"), col("rate_gbps", Number, ""), num("lid"), num("sm_lid"), str("link_layer"),
		}},
	)
}
