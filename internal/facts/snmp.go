package facts

// The facts an SNMP agent tells, besides those the operating system tells over SSH as well (the
// ones with SNMP set in core.go and ssh.go). The words used in values are the BMC's, in bmc.go.
func init() {
	register(
		// What the device says it is, in its maker's words, and the number its maker gave the
		// model.
		Fact{Key: "snmp.description", Type: String, Source: "snmp", Group: "system"},
		Fact{Key: "snmp.object_id", Type: String, Source: "snmp", Group: "system"},
		// Where someone set the device to say it stands.
		Fact{Key: "snmp.location", Type: String, Source: "snmp", Group: "system"},
		Fact{Key: "snmp.firmware", Type: String, Source: "snmp", Group: "system"},
		// The parts that have a serial number: the members of a stack, line cards, power supplies,
		// transceivers. class is chassis, module, power_supply, fan, port, stack or other.
		Fact{Key: "snmp.parts", Type: Table, Source: "snmp", Group: "system", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "class", Type: String},
			{Key: "model", Type: String},
			{Key: "serial", Type: String},
			{Key: "firmware", Type: String},
		}},
		// The columns of bmc.sensors, so that the pages and the rules read both alike.
		Fact{Key: "snmp.sensors", Type: Table, Source: "snmp", Group: "system", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "kind", Type: String},
			{Key: "value", Type: Number, Volatile: true},
			{Key: "unit", Type: String},
			{Key: "status", Type: String},
			{Key: "lower_critical", Type: Number},
			{Key: "lower_warning", Type: Number},
			{Key: "upper_warning", Type: Number},
			{Key: "upper_critical", Type: Number},
		}},

		// What a switch knows of its ports beside net.interfaces: the words someone gave the port,
		// up or down as it is set (the state in net.interfaces is how it is), and when its state
		// last changed. That time is worked out from two clocks and differs a little on every run.
		Fact{Key: "switch.ports", Type: Table, Source: "snmp", Group: "network", Identity: "port", Columns: []Column{
			{Key: "port", Type: String},
			{Key: "alias", Type: String},
			{Key: "admin_state", Type: String},
			{Key: "last_change", Type: String, Volatile: true},
		}},
		// The VLANs of a switch, and which each port is in: vlan is the one of what comes in with
		// no tag, tagged the others, written as 10,20-29.
		Fact{Key: "switch.vlans", Type: Table, Source: "snmp", Group: "network", Identity: "vlan", Columns: []Column{
			{Key: "vlan", Type: Integer},
			{Key: "name", Type: String},
		}},
		Fact{Key: "switch.port_vlans", Type: Table, Source: "snmp", Group: "network", Identity: "port", Columns: []Column{
			{Key: "port", Type: String},
			{Key: "vlan", Type: Integer},
			{Key: "tagged", Type: String},
		}},
		// How many MAC addresses each port has learned. They come and go with the traffic, so the
		// changes are not kept.
		Fact{Key: "switch.macs", Type: Table, Source: "snmp", Group: "network", Identity: "port", Volatile: true, Columns: []Column{
			{Key: "port", Type: String},
			{Key: "macs", Type: Integer},
			{Key: "vlans", Type: String},
		}},
		// Power over Ethernet, for a switch that gives it: state is delivering, searching, off or
		// fault.
		Fact{Key: "switch.poe", Type: Table, Source: "snmp", Group: "network", Identity: "port", Columns: []Column{
			{Key: "port", Type: String},
			{Key: "state", Type: String},
			{Key: "class", Type: Integer},
		}},
		Fact{Key: "switch.poe_watts", Type: Number, Unit: "watts", Source: "snmp", Group: "network", Volatile: true},
		Fact{Key: "switch.poe_budget_watts", Type: Number, Unit: "watts", Source: "snmp", Group: "network"},

		// What a PDU measures itself. The current is that of the phase that carries the most, which
		// is the one that trips first.
		Fact{Key: "pdu.power_watts", Type: Number, Unit: "watts", Source: "snmp", Group: "power", Volatile: true},
		Fact{Key: "pdu.current_amps", Type: Number, Unit: "amps", Source: "snmp", Group: "power", Volatile: true},
		// state is on, off, or empty for an outlet that cannot be switched.
		Fact{Key: "pdu.outlets", Type: Table, Source: "snmp", Group: "power", Identity: "outlet", Columns: []Column{
			{Key: "outlet", Type: String},
			{Key: "name", Type: String},
			{Key: "state", Type: String},
			{Key: "current_amps", Type: Number, Unit: "amps", Volatile: true},
			{Key: "power_watts", Type: Number, Unit: "watts", Volatile: true},
		}},
		// What the parts of a PDU carry, against what they may: kind is input (the whole, or one of several
		// linked units), phase (a phase or a line) or breaker (what one breaker or fuse watches: a bank, a
		// circuit, a branch). status is ok, warning, critical or unknown, as the PDU judges it by the limits set
		// on it. load_percent is of the rating, or as the PDU says it where it gives no rating.
		Fact{Key: "pdu.loads", Type: Table, Source: "snmp", Group: "power", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "kind", Type: String},
			{Key: "current_amps", Type: Number, Unit: "amps", Volatile: true},
			{Key: "rated_amps", Type: Number, Unit: "amps"},
			{Key: "load_percent", Type: Number, Unit: "percent", Volatile: true},
			{Key: "voltage", Type: Number, Unit: "volts", Volatile: true},
			{Key: "power_watts", Type: Number, Unit: "watts", Volatile: true},
			{Key: "status", Type: String},
		}},

		// The sensors of the room, plugged into a PDU, a UPS or a unit of their own. kind is temperature,
		// humidity, dew_point, airflow, pressure, water, smoke, door, motion, vibration, contact or other. probe
		// is the sensor that a reading is of, as one may measure several. state is the word of one that knows
		// only two: dry or wet, clear or smoke, closed or open, quiet or detected, normal or alarm.
		Fact{Key: "env.sensors", Type: Table, Source: "snmp", Group: "room", Identity: "name", Columns: []Column{
			{Key: "name", Type: String},
			{Key: "probe", Type: String},
			{Key: "kind", Type: String},
			{Key: "value", Type: Number, Volatile: true},
			{Key: "unit", Type: String},
			{Key: "state", Type: String},
			{Key: "status", Type: String},
			{Key: "lower_critical", Type: Number},
			{Key: "lower_warning", Type: Number},
			{Key: "upper_warning", Type: Number},
			{Key: "upper_critical", Type: Number},
		}},
	)
}
