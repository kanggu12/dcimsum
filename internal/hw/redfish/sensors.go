package redfish

import (
	"strings"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/stmcginnis/gofish/schemas"
)

// sensor is a sensor row with where it sits, which picks the inlet temperature.
type sensor struct {
	bmc.Sensor
	context string
}

// status is the Status object of the older resources.
type status struct {
	State        string `json:"State"`
	Health       string `json:"Health"`
	HealthRollup string `json:"HealthRollup"`
}

// thresholds are the threshold fields every older reading has.
type thresholds struct {
	LowerThresholdCritical    *float64 `json:"LowerThresholdCritical"`
	LowerThresholdFatal       *float64 `json:"LowerThresholdFatal"`
	LowerThresholdNonCritical *float64 `json:"LowerThresholdNonCritical"`
	UpperThresholdNonCritical *float64 `json:"UpperThresholdNonCritical"`
	UpperThresholdCritical    *float64 `json:"UpperThresholdCritical"`
	UpperThresholdFatal       *float64 `json:"UpperThresholdFatal"`
}

// oldThermal is the Thermal resource that Redfish before 2020.4 has and many BMCs still
// serve. gofish's model of it drops the names of the readings, so it is read here.
type oldThermal struct {
	Temperatures []struct {
		thresholds
		Name            string   `json:"Name"`
		MemberID        string   `json:"MemberId"`
		ReadingCelsius  *float64 `json:"ReadingCelsius"`
		PhysicalContext string   `json:"PhysicalContext"`
		Status          status   `json:"Status"`
	} `json:"Temperatures"`
	Fans []struct {
		thresholds
		Name            string   `json:"Name"`
		FanName         string   `json:"FanName"`
		MemberID        string   `json:"MemberId"`
		Reading         *float64 `json:"Reading"`
		ReadingUnits    string   `json:"ReadingUnits"`
		PhysicalContext string   `json:"PhysicalContext"`
		Status          status   `json:"Status"`
	} `json:"Fans"`
}

// oldPower is the older Power resource, read here for the same reason.
type oldPower struct {
	PowerControl []struct {
		Name               string   `json:"Name"`
		MemberID           string   `json:"MemberId"`
		PowerConsumedWatts *float64 `json:"PowerConsumedWatts"`
		Status             status   `json:"Status"`
	} `json:"PowerControl"`
	Voltages []struct {
		thresholds
		Name            string   `json:"Name"`
		MemberID        string   `json:"MemberId"`
		ReadingVolts    *float64 `json:"ReadingVolts"`
		PhysicalContext string   `json:"PhysicalContext"`
		Status          status   `json:"Status"`
	} `json:"Voltages"`
	PowerSupplies []struct {
		Name               string   `json:"Name"`
		MemberID           string   `json:"MemberId"`
		Model              string   `json:"Model"`
		SerialNumber       string   `json:"SerialNumber"`
		PowerCapacityWatts *float64 `json:"PowerCapacityWatts"`
		PowerInputWatts    *float64 `json:"PowerInputWatts"`
		Status             status   `json:"Status"`
	} `json:"PowerSupplies"`
}

// readSensors fills bmc.sensors: from the Sensors collection where the BMC has one, else
// from the older Thermal and Power.
func (rd *reading) readSensors() error {
	if rd.chassis == nil {
		return nil
	}
	var list []sensor
	if rd.links.Sensors.ID != "" {
		got, err := safely(rd.chassis.Sensors)
		if err := rd.soft(err, "reading the sensors", "bmc.sensors"); err != nil {
			return err
		}
		for _, s := range got {
			if v, ok := fromSensor(s); ok {
				list = append(list, v)
			}
		}
	}
	if len(list) == 0 {
		// An empty Sensors collection is common on BMCs that moved only part of the way to
		// the newer model: the older resources then hold the readings.
		if rd.links.Thermal.ID != "" {
			var th oldThermal
			err := rd.getJSON(rd.links.Thermal.ID, &th)
			if err := rd.soft(err, "reading Thermal", "bmc.sensors"); err != nil {
				return err
			}
			list = append(list, fromThermal(&th)...)
		}
		if p, err := rd.oldPower(); err != nil {
			return err
		} else if p != nil {
			list = append(list, fromPower(p)...)
		}
	}
	// Two sensors of one name are told apart as SNMP's are, the second as "name #2": the rows are
	// known by their names. The DMTF mockup of a cooling unit names two of its sensors Primary
	// Heat Load.
	seen := map[string]int{}
	for i := range list {
		list[i].Name = uniqueName(seen, list[i].Name)
	}
	rd.sensors = list
	if len(list) > 0 {
		rows := make([]map[string]any, 0, len(list))
		for _, s := range list {
			rows = append(rows, s.Row())
		}
		rd.res.Facts["bmc.sensors"] = rows
	}
	return nil
}

// oldPower reads the older Power resource once.
func (rd *reading) oldPower() (*oldPower, error) {
	if rd.powerRead || rd.links.Power.ID == "" {
		return rd.power, nil
	}
	rd.powerRead = true
	var p oldPower
	err := rd.getJSON(rd.links.Power.ID, &p)
	if err != nil {
		return nil, rd.soft(err, "reading Power", "bmc.power_watts")
	}
	rd.power = &p
	return rd.power, nil
}

// fromSensor is a row from a Sensor resource; false for a sensor that is absent or switched
// off, which has nothing to show.
func fromSensor(s *schemas.Sensor) (sensor, bool) {
	state := string(s.Status.State)
	if state == "Absent" || state == "Disabled" {
		return sensor{}, false
	}
	name := s.Name
	if name == "" {
		name = s.ID
	}
	kind := kindOf(string(s.ReadingType), s.ReadingUnits, string(s.PhysicalContext), name)
	v := sensor{context: string(s.PhysicalContext)}
	v.Name, v.Kind, v.Unit = name, kind, unitOf(s.ReadingUnits, kind)
	v.Value = copyOf(s.Reading)
	// Critical is the line the BMC calls critical, or fatal where it gives only that.
	v.LowerCritical = firstOf(s.Thresholds.LowerCritical.Reading, s.Thresholds.LowerFatal.Reading)
	v.LowerWarning = copyOf(s.Thresholds.LowerCaution.Reading)
	v.UpperWarning = copyOf(s.Thresholds.UpperCaution.Reading)
	v.UpperCritical = firstOf(s.Thresholds.UpperCritical.Reading, s.Thresholds.UpperFatal.Reading)
	v.Status = statusOf(string(s.Status.Health), &v.Sensor)
	return v, true
}

// fromThermal is the rows of an older Thermal resource.
func fromThermal(th *oldThermal) []sensor {
	var out []sensor
	for _, t := range th.Temperatures {
		if t.Status.State == "Absent" || t.Status.State == "Disabled" {
			continue
		}
		v := sensor{context: t.PhysicalContext}
		v.Name, v.Kind, v.Unit, v.Value = nameOf(t.Name, t.MemberID, "Temperature"), bmc.Temperature, "celsius", copyOf(t.ReadingCelsius)
		t.thresholds.set(&v.Sensor)
		v.Status = statusOf(t.Status.Health, &v.Sensor)
		out = append(out, v)
	}
	for _, f := range th.Fans {
		if f.Status.State == "Absent" || f.Status.State == "Disabled" {
			continue
		}
		v := sensor{context: f.PhysicalContext}
		// Name took the place of FanName in later versions; either may be there.
		name := nameOf(f.Name, f.FanName, "")
		v.Name, v.Kind, v.Value = nameOf(name, f.MemberID, "Fan"), bmc.Fan, copyOf(f.Reading)
		// Fans read in RPM or in percent of full speed.
		v.Unit = "rpm"
		if strings.EqualFold(f.ReadingUnits, "Percent") {
			v.Unit = "percent"
		}
		f.thresholds.set(&v.Sensor)
		v.Status = statusOf(f.Status.Health, &v.Sensor)
		out = append(out, v)
	}
	return out
}

// fromPower is the rows of an older Power resource: its voltages, and the total power draw
// as a power sensor so that the table has it as the newer model does.
func fromPower(p *oldPower) []sensor {
	var out []sensor
	for _, pc := range p.PowerControl {
		if pc.PowerConsumedWatts == nil {
			continue
		}
		v := sensor{context: "Chassis"}
		v.Name, v.Kind, v.Unit, v.Value = nameOf(pc.Name, pc.MemberID, "Power"), bmc.Power, "watts", copyOf(pc.PowerConsumedWatts)
		v.Status = statusOf(pc.Status.Health, &v.Sensor)
		out = append(out, v)
	}
	for _, vt := range p.Voltages {
		if vt.Status.State == "Absent" || vt.Status.State == "Disabled" {
			continue
		}
		v := sensor{context: vt.PhysicalContext}
		v.Name, v.Kind, v.Unit, v.Value = nameOf(vt.Name, vt.MemberID, "Voltage"), bmc.Voltage, "volts", copyOf(vt.ReadingVolts)
		vt.thresholds.set(&v.Sensor)
		v.Status = statusOf(vt.Status.Health, &v.Sensor)
		out = append(out, v)
	}
	return out
}

// set copies the older thresholds onto a row.
func (t thresholds) set(s *bmc.Sensor) {
	s.LowerCritical = firstOf(t.LowerThresholdCritical, t.LowerThresholdFatal)
	s.LowerWarning = copyOf(t.LowerThresholdNonCritical)
	s.UpperWarning = copyOf(t.UpperThresholdNonCritical)
	s.UpperCritical = firstOf(t.UpperThresholdCritical, t.UpperThresholdFatal)
}

// statusOf is a sensor's status: the BMC's own health where it gives one, else judged from
// the reading and the thresholds.
func statusOf(health string, s *bmc.Sensor) string {
	if h := healthOf(health); h != "" {
		return h
	}
	return bmc.Judge(s)
}

// kindOf says what a sensor measures, from its reading type, else its units, else where it
// sits and its name.
func kindOf(readingType, units, context, name string) string {
	switch readingType {
	case "Temperature":
		return bmc.Temperature
	case "Rotational":
		return bmc.Fan
	case "Voltage":
		return bmc.Voltage
	case "Current":
		return bmc.Current
	case "Power":
		return bmc.Power
	}
	switch units {
	case "Cel":
		return bmc.Temperature
	case "V":
		return bmc.Voltage
	case "A":
		return bmc.Current
	case "W":
		return bmc.Power
	case "RPM", "{rev}/min":
		return bmc.Fan
	}
	// A fan read in percent of full speed: only where it sits or its name says fan.
	if context == "Fan" || strings.Contains(strings.ToLower(name), "fan") {
		return bmc.Fan
	}
	return bmc.Other
}

// unitOf is a Redfish unit (UCUM) in the words the fact catalog uses for units.
func unitOf(units, kind string) string {
	switch units {
	case "Cel":
		return "celsius"
	case "V":
		return "volts"
	case "A":
		return "amps"
	case "W":
		return "watts"
	case "RPM", "{rev}/min":
		return "rpm"
	case "%":
		return "percent"
	case "kW.h":
		return "kwh"
	case "J":
		return "joules"
	case "":
		// No unit given: the usual one for the kind.
		return map[string]string{bmc.Temperature: "celsius", bmc.Voltage: "volts", bmc.Current: "amps", bmc.Power: "watts"}[kind]
	}
	return strings.ToLower(units)
}

// readWatts fills bmc.power_watts: the chassis' EnvironmentMetrics in the newer model, else
// the older Power, else a total power sensor.
func (rd *reading) readWatts() error {
	if rd.chassis == nil {
		return nil
	}
	if rd.links.EnvironmentMetrics.ID != "" {
		em, err := safely(rd.chassis.EnvironmentMetrics)
		if err := rd.soft(err, "reading EnvironmentMetrics", "bmc.power_watts"); err != nil {
			return err
		}
		if em != nil && em.PowerWatts.Reading != nil {
			rd.res.Facts["bmc.power_watts"] = bmc.Round(*em.PowerWatts.Reading)
			return nil
		}
	}
	p, err := rd.oldPower()
	if err != nil {
		return err
	}
	if p != nil {
		for _, pc := range p.PowerControl {
			if pc.PowerConsumedWatts != nil {
				rd.res.Facts["bmc.power_watts"] = bmc.Round(*pc.PowerConsumedWatts)
				return nil
			}
		}
	}
	// A power sensor for the whole chassis, as BMCs with only a Sensors collection have.
	for _, s := range rd.sensors {
		n := strings.ToLower(s.Name)
		if s.Kind == bmc.Power && s.Value != nil && (s.context == "Chassis" || strings.Contains(n, "total") || strings.Contains(n, "system")) {
			rd.res.Facts["bmc.power_watts"] = bmc.Round(*s.Value)
			return nil
		}
	}
	return nil
}

// readInlet fills bmc.inlet_temp_c: a temperature sensor at the air intake, else one named
// inlet or intake, else the thermal summary's intake, else the ambient one.
func (rd *reading) readInlet() error {
	pick := func(match func(sensor) bool) bool {
		for _, s := range rd.sensors {
			if s.Kind == bmc.Temperature && s.Value != nil && match(s) {
				rd.res.Facts["bmc.inlet_temp_c"] = bmc.Round(*s.Value)
				return true
			}
		}
		return false
	}
	named := func(words ...string) func(sensor) bool {
		return func(s sensor) bool {
			n := strings.ToLower(s.Name)
			for _, w := range words {
				if strings.Contains(n, w) {
					return true
				}
			}
			return false
		}
	}
	if pick(func(s sensor) bool { return s.context == "Intake" }) || pick(named("inlet", "intake")) {
		return nil
	}
	// The newer model's summary names the intake reading even when no sensor says where
	// it sits.
	var summary *schemas.TemperatureSummary
	if rd.chassis != nil && rd.links.ThermalSubsystem.ID != "" {
		ts, err := safely(rd.chassis.ThermalSubsystem)
		if err := rd.soft(err, "reading ThermalSubsystem", "bmc.inlet_temp_c"); err != nil {
			return err
		}
		if ts != nil {
			tm, err := safely(ts.ThermalMetrics)
			if err := rd.soft(err, "reading ThermalMetrics", "bmc.inlet_temp_c"); err != nil {
				return err
			}
			if tm != nil {
				summary = &tm.TemperatureSummaryCelsius
			}
		}
	}
	if summary != nil && summary.Intake.Reading != nil {
		rd.res.Facts["bmc.inlet_temp_c"] = bmc.Round(*summary.Intake.Reading)
		return nil
	}
	if pick(func(s sensor) bool { return s.context == "Room" }) || pick(named("ambient")) {
		return nil
	}
	if summary != nil && summary.Ambient.Reading != nil {
		rd.res.Facts["bmc.inlet_temp_c"] = bmc.Round(*summary.Ambient.Reading)
	}
	return nil
}

// copyOf is a copy of an optional number, so rows never share memory with gofish objects.
func copyOf(v *float64) *float64 {
	if v == nil {
		return nil
	}
	c := *v
	return &c
}

// firstOf is the first of two optional numbers that is set.
func firstOf(a, b *float64) *float64 {
	if a != nil {
		return copyOf(a)
	}
	return copyOf(b)
}

// nameOf is the first non-empty of a name, a member id and a fallback.
func nameOf(name, id, fallback string) string {
	switch {
	case strings.TrimSpace(name) != "":
		return strings.TrimSpace(name)
	case id != "" && fallback != "":
		return fallback + " " + id
	case id != "":
		return id
	}
	return fallback
}
