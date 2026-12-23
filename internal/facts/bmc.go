package facts

// The facts read from a BMC, over Redfish or IPMI, besides the few in core.go. Both protocols
// report the same keys, so a device whose BMC moves from IPMI to Redfish keeps its history; what
// one of them cannot read is reported missing as unsupported.
//
// Words used in values, so that pages and filters can rely on them:
//   - health and status: ok, warning, critical (and unknown for a sensor that gives no status)
//   - sensor kind: temperature, fan, voltage, current, power, other
//   - event severity: info, warning, critical
//   - power supply state: ok, warning, critical, absent, unknown
//   - link: up, down, or empty when the BMC does not say
func init() {
	register(
		// The state of the machine, read every few minutes.
		Fact{Key: "bmc.health", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.sensors", Type: Table, Source: "bmc", Group: "bmc", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "kind", Type: String},
			// The unit of value differs by row; the unit column names it.
			{Key: "value", Type: Number, Volatile: true},
			{Key: "unit", Type: String},
			{Key: "status", Type: String},
			// Thresholds the BMC gives; null where it gives none. Warning is the line the
			// BMC calls non-critical or caution, critical the one it calls critical.
			{Key: "lower_critical", Type: Number},
			{Key: "lower_warning", Type: Number},
			{Key: "upper_warning", Type: Number},
			{Key: "upper_critical", Type: Number},
		}},

		// The BMC itself.
		Fact{Key: "bmc.vendor", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.model", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.firmware", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.mac", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.ip", Type: String, Source: "bmc", Group: "bmc"},
		// The Redfish version the service says it speaks, or the IPMI version of the BMC.
		Fact{Key: "bmc.redfish_version", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.ipmi_version", Type: String, Source: "bmc", Group: "bmc"},
		// The ways the BMC serves a graphical console, as its Redfish manager names them, where it
		// says that one is turned on.
		Fact{Key: "bmc.graphical_console", Type: String, Source: "bmc", Group: "bmc"},
		// The RMCP+ cipher suite the BMC accepted: the earlier tool could not read BMCs that
		// refuse suite 1, and seeing which one works helps when a BMC stops answering.
		// By how many seconds the clock of the BMC is ahead: its log is written by it.
		Fact{Key: "bmc.clock_offset_seconds", Type: Number, Unit: "seconds", Source: "bmc", Group: "bmc", Volatile: true},
		Fact{Key: "bmc.ipmi_cipher_suite", Type: Integer, Source: "bmc", Group: "bmc"},
		// The newest 200 entries of the BMC's event log, newest first.
		Fact{Key: "bmc.sel", Type: Table, Source: "bmc", Group: "bmc", Identity: "id", Volatile: true, Columns: []Column{
			{Key: "id", Type: String},
			// RFC 3339 in UTC, or empty when the BMC did not know the time when it logged
			// the event (an IPMI time stamp from before the clock was set).
			{Key: "time", Type: String},
			{Key: "severity", Type: String},
			{Key: "message", Type: String},
			{Key: "sensor", Type: String},
		}},

		// What the machine is, as its BMC knows it.
		Fact{Key: "bmc.system.uuid", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.system.sku", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.system.asset_tag", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.chassis.serial", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.board.serial", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.bios.version", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.cpu_count", Type: Integer, Source: "bmc", Group: "cpu"},
		Fact{Key: "bmc.cpu_cores", Type: Integer, Source: "bmc", Group: "cpu"},
		Fact{Key: "bmc.psus", Type: Table, Source: "bmc", Group: "system", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "state", Type: String},
			// What the supply can give, and what it draws now.
			{Key: "capacity_watts", Type: Number, Unit: "watts"},
			{Key: "input_watts", Type: Number, Unit: "watts", Volatile: true},
			{Key: "model", Type: String},
			{Key: "serial", Type: String},
		}},
		// The machine's network ports as the BMC lists them, for matching against cables and
		// what SSH saw.
		// The memory modules and the GPUs the BMC sees. state is the BMC's word for whether it uses one.
		Fact{Key: "bmc.dimms", Type: Table, Source: "bmc", Group: "memory", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "size_bytes", Type: Integer, Unit: "bytes"},
			{Key: "type", Type: String},
			{Key: "manufacturer", Type: String},
			{Key: "part_number", Type: String},
			{Key: "serial", Type: String},
			{Key: "health", Type: String},
			{Key: "state", Type: String},
		}},
		Fact{Key: "bmc.gpus", Type: Table, Source: "bmc", Group: "gpu", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "model", Type: String},
			{Key: "manufacturer", Type: String},
			{Key: "serial", Type: String},
			{Key: "health", Type: String},
			{Key: "state", Type: String},
		}},
		Fact{Key: "bmc.nics", Type: Table, Source: "bmc", Group: "network", Identity: "mac", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "mac", Type: String},
			{Key: "speed_mbps", Type: Integer, Unit: "mbps"},
			{Key: "link", Type: String},
		}},
		Fact{Key: "bmc.drives", Type: Table, Source: "bmc", Group: "storage", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "model", Type: String},
			{Key: "serial", Type: String},
			{Key: "capacity_bytes", Type: Integer, Unit: "bytes"},
			// hdd or ssd, or empty when the BMC does not say.
			{Key: "media", Type: String},
			// SATA, SAS, NVMe and the like, as the BMC says it.
			{Key: "protocol", Type: String},
			{Key: "health", Type: String},
		}},
	)
}
