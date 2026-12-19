package facts

// The facts the device lists and the drift check read. Both sources add the rest of theirs in
// their own files (ssh.go, bmc.go), so that the people working on each do not edit one list.
func init() {
	register(
		Fact{Key: "os.hostname", Type: String, Source: "ssh", Group: "system", SNMP: true},
		Fact{Key: "os.fqdn", Type: String, Source: "ssh", Group: "system"},
		Fact{Key: "os.name", Type: String, Source: "ssh", Group: "software"},
		Fact{Key: "system.manufacturer", Type: String, Source: "ssh", Group: "system", SNMP: true},
		Fact{Key: "system.product", Type: String, Source: "ssh", Group: "system", SNMP: true},
		Fact{Key: "system.serial", Type: String, Source: "ssh", Group: "system", SNMP: true, Root: true},
		Fact{Key: "cpu.model", Type: String, Source: "ssh", Group: "cpu"},
		Fact{Key: "memory.total_bytes", Type: Integer, Unit: "bytes", Source: "ssh", Group: "memory"},

		Fact{Key: "bmc.power_state", Type: String, Source: "bmc", Group: "bmc"},
		Fact{Key: "bmc.power_watts", Type: Number, Unit: "watts", Source: "bmc", Group: "bmc", Volatile: true},
		Fact{Key: "bmc.inlet_temp_c", Type: Number, Unit: "celsius", Source: "bmc", Group: "bmc", Volatile: true},
		Fact{Key: "bmc.system.manufacturer", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.system.model", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.system.serial", Type: String, Source: "bmc", Group: "system"},
		Fact{Key: "bmc.memory_total_bytes", Type: Integer, Unit: "bytes", Source: "bmc", Group: "memory"},
		Fact{Key: "bmc.cpu_model", Type: String, Source: "bmc", Group: "cpu"},
	)
}
