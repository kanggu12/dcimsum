package health

// The faults of what keeps the racks powered and cool: a UPS on its battery, a battery that is
// low, a cooling unit with an alarm, and water where there should be none.
const (
	// LeakDetected: a leak detector of a BMC, or a cooling unit's own sensor, says there is water.
	// Subject is the detector's name, empty for the one sensor of a cooling unit, and Detail where
	// the detector is. It is critical whatever the detector calls it: water spreads.
	LeakDetected = "leak.detected"
	// PowerOnBattery: a UPS gives its power from the battery. Value is how long the battery would
	// last, in seconds, when the UPS says it.
	PowerOnBattery = "power.on_battery"
	// PowerBatteryLow: a UPS says that its battery is low or used up. Value is the charge left in
	// percent, when it says it.
	PowerBatteryLow = "power.battery_low"
	// CoolingAlarm: a cooling unit has an alarm. Subject is the alarm's description.
	CoolingAlarm = "cooling.alarm"
)

// plantFacts are the facts these rules read, which the store reads with the others.
var plantFacts = []string{"ups.on_battery", "ups.battery_status", "ups.charge_pct", "ups.runtime_seconds", "ups.load_pct", "cooling.leak", "cooling.alarms", "bmc.leaks"}

func init() { Facts = append(Facts, plantFacts...) }

// plant finds those faults. A state the device told stays true until it tells another, also
// while it does not answer: that it stopped answering is a fault of its own, and the battery it
// was on has not come back by it.
func (c *checker) plant() {
	for _, d := range c.rows("bmc.leaks") {
		if s := text(d, "state"); s == "warning" || s == "critical" {
			c.add(Issue{Code: LeakDetected, Subject: text(d, "name"), Level: Critical, Detail: text(d, "place")})
		}
	}
	var leak bool
	if c.read("cooling.leak", &leak) && leak {
		// The unit has one sensor of its own, under it, and the fault is the unit's.
		c.add(Issue{Code: LeakDetected, Level: Critical})
	}
	for _, a := range c.rows("cooling.alarms") {
		c.add(Issue{Code: CoolingAlarm, Subject: text(a, "alarm"), Level: Warning})
	}
	var onBattery bool
	var charge, runtime float64
	hasCharge := c.read("ups.charge_pct", &charge)
	if c.read("ups.on_battery", &onBattery) && onBattery {
		i := Issue{Code: PowerOnBattery, Level: Warning}
		if c.read("ups.runtime_seconds", &runtime) {
			i.Value, i.Unit = &runtime, "seconds"
		}
		c.add(i)
	}
	var load float64
	if !c.silent(NoSNMP, c.in.SNMP) && c.read("ups.load_pct", &load) {
		l := c.in.Limits
		c.reading(Issue{Code: UPSLoad, Unit: "percent"}, load, l.UPSWarning, l.UPSCritical, l.RecoverPercent)
	}
	var battery string
	if c.read("ups.battery_status", &battery) && (battery == "low" || battery == "depleted") {
		i := Issue{Code: PowerBatteryLow, Level: Critical, Detail: battery}
		if hasCharge {
			i.Value, i.Unit = &charge, "percent"
		}
		c.add(i)
	}
}
