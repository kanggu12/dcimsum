package facts

// What a UPS and a cooling unit tell over SNMP, and the leak detectors a BMC tells of over Redfish.
// The words of the states are those of the lists they come from (UPS-MIB, PowerNet-MIB, Redfish's
// LeakDetector), in lower case.
func init() {
	register(
		// Where the output of a UPS comes from: normal, bypass, battery, booster, reducer, none or
		// other. on_battery is the same said as yes or no, also for a unit that gives no source.
		Fact{Key: "ups.output_source", Type: String, Source: "snmp", Group: "power"},
		Fact{Key: "ups.on_battery", Type: Bool, Source: "snmp", Group: "power"},
		// normal, low, depleted or unknown, as the unit judges it by its own setting of how long a
		// battery must last.
		Fact{Key: "ups.battery_status", Type: String, Source: "snmp", Group: "power"},
		// How long it has been on battery this time, 0 while it is not.
		Fact{Key: "ups.seconds_on_battery", Type: Number, Unit: "seconds", Source: "snmp", Group: "power", Volatile: true},
		// How long the battery would last at the present load.
		Fact{Key: "ups.runtime_seconds", Type: Number, Unit: "seconds", Source: "snmp", Group: "power", Volatile: true},
		Fact{Key: "ups.charge_pct", Type: Number, Unit: "percent", Source: "snmp", Group: "power", Volatile: true},
		// The lowest voltage of the lines in and out, the power out of all of them and the load of
		// the line that carries the most, in percent of what the unit can give.
		Fact{Key: "ups.input_volts", Type: Number, Unit: "volts", Source: "snmp", Group: "power", Volatile: true},
		Fact{Key: "ups.output_volts", Type: Number, Unit: "volts", Source: "snmp", Group: "power", Volatile: true},
		Fact{Key: "ups.output_watts", Type: Number, Unit: "watts", Source: "snmp", Group: "power", Volatile: true},
		Fact{Key: "ups.load_pct", Type: Number, Unit: "percent", Source: "snmp", Group: "power", Volatile: true},
		// How many alarms the unit has now.
		Fact{Key: "ups.alarms", Type: Integer, Source: "snmp", Group: "power"},

		// A cooling unit: whether it runs (on, idle or standby), the air it gives and takes back, the
		// air in front of the racks, its fans and how much heat it takes away, in watts.
		Fact{Key: "cooling.mode", Type: String, Source: "snmp", Group: "cooling"},
		Fact{Key: "cooling.supply_c", Type: Number, Unit: "celsius", Source: "snmp", Group: "cooling", Volatile: true},
		Fact{Key: "cooling.return_c", Type: Number, Unit: "celsius", Source: "snmp", Group: "cooling", Volatile: true},
		Fact{Key: "cooling.inlet_c", Type: Number, Unit: "celsius", Source: "snmp", Group: "cooling", Volatile: true},
		Fact{Key: "cooling.fan_pct", Type: Number, Unit: "percent", Source: "snmp", Group: "cooling", Volatile: true},
		Fact{Key: "cooling.output_watts", Type: Number, Unit: "watts", Source: "snmp", Group: "cooling", Volatile: true},
		// The unit's own leak sensor, under it.
		Fact{Key: "cooling.leak", Type: Bool, Source: "snmp", Group: "cooling"},
		// The alarms the unit has now, by their description, with the unit's number for each.
		Fact{Key: "cooling.alarms", Type: Table, Source: "snmp", Group: "cooling", Identity: "alarm", Columns: []Column{
			{Key: "alarm", Type: String},
			{Key: "code", Type: Integer},
		}},

		// The leak detectors a BMC has, of a server cooled by liquid, a rack or a coolant
		// distribution unit. kind is moisture or float_switch; state is ok, warning or critical
		// (a leak), unavailable or absent.
		Fact{Key: "bmc.leaks", Type: Table, Source: "bmc", Group: "bmc", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "kind", Type: String},
			{Key: "state", Type: String},
			{Key: "place", Type: String},
		}},
	)
}
