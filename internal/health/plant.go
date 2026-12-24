package health

import "fmt"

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
	// BankOver: a phase or a breaker of a PDU carries more than a limit of the settings allows of its
	// rating, or more than the PDU itself takes for right. Subject is its name, Value the percent of its
	// rating, or its amps where the rating is not known, and Detail the amps it carries and may carry.
	BankOver = "snmp.bank_over"
	// Smoke: a smoke detector of the room has found some. Subject is its name.
	Smoke = "snmp.smoke"
	// BatteryReplace: a UPS says that its battery is to be replaced. SelfTest: the last test it made of
	// itself failed; Detail is the day of it, as the unit writes it.
	BatteryReplace = "snmp.battery_replace"
	SelfTest       = "snmp.self_test"
)

// plantFacts are the facts these rules read, which the store reads with the others.
var plantFacts = []string{"ups.on_battery", "ups.battery_status", "ups.charge_pct", "ups.runtime_seconds", "ups.load_pct", "cooling.leak", "cooling.alarms", "bmc.leaks",
	"ups.battery_replace", "ups.self_test", "ups.self_test_on", "pdu.loads", "env.sensors"}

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
	var replace bool
	if c.read("ups.battery_replace", &replace) && replace {
		c.add(Issue{Code: BatteryReplace, Level: Warning})
	}
	var test string
	if c.read("ups.self_test", &test) && test == "failed" {
		i := Issue{Code: SelfTest, Level: Warning}
		c.read("ups.self_test_on", &i.Detail)
		c.add(i)
	}
	c.banks()
	c.room()
}

// banks finds the phases and the breakers of a PDU that carry too much. The limits of the settings are of
// the rating; what the PDU says by the limits set on it counts as well, and the worse of the two holds.
func (c *checker) banks() {
	if c.silent(NoSNMP, c.in.SNMP) {
		return
	}
	loads := c.rows("pdu.loads")
	parts := false
	for _, l := range loads {
		parts = parts || text(l, "kind") != "input"
	}
	l := c.in.Limits
	for _, r := range loads {
		if parts && text(r, "kind") == "input" {
			// The whole of a PDU is its phases, and is held against its rating with the chain of power.
			continue
		}
		i := Issue{Code: BankOver, Subject: text(r, "name"), Level: levelOf(text(r, "status"))}
		amps, measured := r["current_amps"].(float64)
		rated, known := r["rated_amps"].(float64)
		if measured && known {
			i.Detail = fmt.Sprintf("%.3g A / %.3g A", amps, rated)
		}
		if pct, ok := r["load_percent"].(float64); ok {
			i.Value, i.Unit = &pct, "percent"
			level, limit := Past(pct, l.BankWarning, l.BankCritical, l.RecoverPercent, c.in.Open[Issue{Code: i.Code, Subject: Short(i.Subject)}.Key()])
			if level == Critical || i.Level == "" && level != "" {
				i.Level, i.Limit = level, &limit
			}
		} else if measured {
			i.Value, i.Unit = &amps, "amps"
		}
		if i.Level != "" {
			c.add(i)
		}
	}
}

// room finds what the sensors of the room say is wrong. Water and smoke are faults of their own; of the
// others the status is the sensor's own, by the limits set on it, and an open door is no fault.
func (c *checker) room() {
	for _, s := range c.rows("env.sensors") {
		name := text(s, "name")
		switch kind := text(s, "kind"); {
		case kind == "water" && text(s, "state") == "wet":
			c.add(Issue{Code: LeakDetected, Subject: name, Level: Critical})
		case kind == "smoke" && text(s, "state") == "smoke":
			c.add(Issue{Code: Smoke, Subject: name, Level: Critical})
		case kind == "door":
		default:
			level := levelOf(text(s, "status"))
			if level == "" {
				continue
			}
			i := Issue{Code: Sensor, Subject: name, Level: level}
			if v, ok := s["value"].(float64); ok {
				if c.silent(NoSNMP, c.in.SNMP) {
					// How warm it was before it went silent says nothing of now.
					continue
				}
				i.Value, i.Unit = &v, text(s, "unit")
			} else {
				i.Detail = text(s, "state")
			}
			c.add(i)
		}
	}
}
