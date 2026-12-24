package ipmi

import (
	"fmt"
	"net"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bougou/go-ipmi/pkg/types"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
	"github.com/kanggu12/dcimsum/internal/model"
)

// Snapshot is what one read got from a BMC, before it is turned into facts. Keeping the two
// apart lets the tests turn recorded answers of a real IPMI BMC into facts without one.
type Snapshot struct {
	// Suite is the cipher suite the BMC accepted.
	Suite   uint8
	Chassis *Chassis
	Sensors []*types.Sensor
	// DCMIWatts is the power draw from DCMI, nil where the BMC has none.
	DCMIWatts *float64
	Device    *Device
	GUID      *[16]byte
	FRU       *types.FRU
	LAN       *LAN
	SEL       []*types.SEL
	// SELRead says the event log was read to its end (an empty log is then a fact too).
	SELRead bool
	// Recent are the entries a short read found that were added since the read before it.
	Recent []*types.SEL
	// Clock is what the BMC's clock said, for its log is written by it, and Read when it was asked.
	Clock   *time.Time
	Read    time.Time
	Partial bool
	Missing map[string]string
}

// Chassis is the part of Get Chassis Status used.
type Chassis struct {
	PowerOn bool
	// Fault is any of power fault, power control fault, overload and interlock.
	Fault bool
}

// Device is the part of Get Device ID used.
type Device struct {
	Firmware       string
	IPMIVersion    string
	ManufacturerID uint32
	ProductID      uint16
}

// LAN is the BMC's own network settings.
type LAN struct {
	IP, Mask, MAC string
}

// vendors are the IANA enterprise numbers of common server makers, as BMCs report them in
// Get Device ID. Others are left out rather than shown as a bare number.
var vendors = map[uint32]string{
	2:     "IBM",
	11:    "HPE",
	343:   "Intel",
	674:   "Dell",
	2011:  "Huawei",
	5771:  "Cisco",
	7244:  "Quanta",
	10368: "Fujitsu",
	10876: "Supermicro",
	15370: "Gigabyte",
	19046: "Lenovo",
	20974: "American Megatrends",
	37945: "Inspur",
	49871: "OpenBMC",
}

// Result turns the snapshot into facts.
func (s *Snapshot) Result(scope collect.Scope) *collect.Result {
	res := bmc.NewResult()
	res.Partial = s.Partial
	for k, v := range s.Missing {
		res.Missing[k] = v
	}
	f := res.Facts
	health := ""
	if s.Chassis != nil {
		f["bmc.power_state"] = map[bool]string{true: "on", false: "off"}[s.Chassis.PowerOn]
		if s.Chassis.Fault {
			health = bmc.Critical
		}
	}
	var rows []map[string]any
	var sensors []bmc.Sensor
	for _, raw := range s.Sensors {
		if row, ok := sensorRow(raw); ok {
			sensors = append(sensors, row)
			rows = append(rows, row.Row())
			health = bmc.Worse(health, row.Status)
		}
	}
	if rows != nil {
		f["bmc.sensors"] = rows
		// IPMI has no health of the whole machine; the worst sensor stands in for it.
		if health == "" {
			health = bmc.OK
		}
	}
	if health != "" {
		f["bmc.health"] = health
	}
	if w := watts(s.DCMIWatts, sensors); w != nil {
		f["bmc.power_watts"] = bmc.Round(*w)
	}
	if t := inlet(s.Sensors); t != nil {
		f["bmc.inlet_temp_c"] = bmc.Round(*t)
	}
	if scope != collect.Status {
		s.inventory(res)
	}
	var ahead time.Duration
	if s.Clock != nil {
		if ahead = s.Clock.Sub(s.Read).Round(time.Second); scope != collect.Status {
			f["bmc.clock_offset_seconds"] = ahead.Seconds()
		}
	}
	log := selEvents(append(slices.Clone(s.SEL), s.Recent...), s.Sensors)
	res.Events = bmc.Handed(log, ahead)
	for i, e := range log {
		// The same entry is read from inside the machine as well, where its words are another program's.
		id, _ := strconv.Atoi(e.ID)
		res.Events[i].Ref = collect.SELRef(uint16(id), e.Time)
	}
	bmc.Finish(res, scope)
	return res
}

// inventory adds what only a full read covers.
func (s *Snapshot) inventory(res *collect.Result) {
	f := res.Facts
	if s.Suite != 0 {
		f["bmc.ipmi_cipher_suite"] = int64(s.Suite)
	}
	if d := s.Device; d != nil {
		bmc.SetString(f, "bmc.firmware", d.Firmware)
		bmc.SetString(f, "bmc.ipmi_version", d.IPMIVersion)
		bmc.SetString(f, "bmc.vendor", vendors[d.ManufacturerID])
	}
	if s.GUID != nil {
		// The system GUID in SMBIOS byte order, as dmidecode and the OS show it.
		if u, err := types.ParseGUID(s.GUID[:], types.GUIDModeSMBIOS); err == nil {
			bmc.SetString(f, "bmc.system.uuid", strings.ToLower(u.String()))
		}
	}
	if fru := s.FRU; fru != nil {
		if p := fru.ProductInfoArea; p != nil {
			bmc.SetString(f, "bmc.system.manufacturer", text(p.Manufacturer))
			bmc.SetString(f, "bmc.system.model", text(p.Name))
			bmc.SetString(f, "bmc.system.serial", text(p.SerialNumber))
			bmc.SetString(f, "bmc.system.sku", text(p.PartModel))
			bmc.SetString(f, "bmc.system.asset_tag", text(p.AssetTag))
		}
		if b := fru.BoardInfoArea; b != nil {
			bmc.SetString(f, "bmc.board.serial", text(b.SerialNumber))
			if _, ok := f["bmc.system.manufacturer"]; !ok {
				// No product area: the board maker is the best there is.
				bmc.SetString(f, "bmc.system.manufacturer", text(b.Manufacturer))
			}
		}
		if c := fru.ChassisInfoArea; c != nil {
			bmc.SetString(f, "bmc.chassis.serial", text(c.SerialNumber))
		}
	}
	if l := s.LAN; l != nil {
		ip := net.ParseIP(l.IP).To4()
		mac := bmc.MAC(l.MAC)
		if mac != "" {
			f["bmc.mac"] = mac
		}
		if ip != nil && !ip.IsUnspecified() {
			f["bmc.ip"] = ip.String()
			addr := ip.String()
			if m := net.ParseIP(l.Mask).To4(); m != nil {
				if ones, bits := net.IPMask(m).Size(); bits > 0 && ones > 0 {
					// The prefix, as the SSH side writes addresses.
					addr += "/" + strconv.Itoa(ones)
				}
			}
			res.Addresses = []model.ObservedAddress{{Interface: "bmc", Address: addr, MAC: mac}}
		} else if mac != "" {
			res.Addresses = []model.ObservedAddress{{Interface: "bmc", MAC: mac}}
		}
	}
	if s.SELRead {
		f["bmc.sel"] = selRows(s.SEL, s.Sensors)
	}
}

// text is a FRU field as a string.
func text(b []byte) string {
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

// sensorRow is a row from an SDR sensor. Only threshold sensors with an analog reading are
// rows: the discrete ones (presence, state bits) have no value to show.
func sensorRow(s *types.Sensor) (bmc.Sensor, bool) {
	if s == nil || s.NotPresent || strings.TrimSpace(s.Name) == "" || !s.IsThreshold() || !s.HasAnalogReading {
		return bmc.Sensor{}, false
	}
	kind := kindOf(s)
	row := bmc.Sensor{Name: strings.TrimSpace(s.Name), Kind: kind, Unit: unitOf(s, kind), Status: bmc.Unknown}
	if s.ReadingAvailable && !s.ScanningDisabled {
		row.Value = bmc.Float(bmc.Round(s.Value))
		row.Status = thresholdStatus(string(s.Threshold.ThresholdStatus))
	}
	// Each threshold only where the BMC says it can be read, and none where they were not: those of a sensor
	// that is not scanned, as when the machine is off, are not asked for, and all of them are 0 then.
	l := &s.Threshold
	read := l.LNR != 0 || l.LCR != 0 || l.LNC != 0 || l.UNC != 0 || l.UCR != 0 || l.UNR != 0
	at := func(t types.SensorThresholdType, v float64) *float64 {
		if read && s.IsThresholdReadable(t) {
			return bmc.Float(bmc.Round(v))
		}
		return nil
	}
	row.LowerCritical = at(types.SensorThresholdType_LCR, s.Threshold.LCR)
	if row.LowerCritical == nil {
		row.LowerCritical = at(types.SensorThresholdType_LNR, s.Threshold.LNR)
	}
	row.LowerWarning = at(types.SensorThresholdType_LNC, s.Threshold.LNC)
	row.UpperWarning = at(types.SensorThresholdType_UNC, s.Threshold.UNC)
	row.UpperCritical = at(types.SensorThresholdType_UCR, s.Threshold.UCR)
	if row.UpperCritical == nil {
		row.UpperCritical = at(types.SensorThresholdType_UNR, s.Threshold.UNR)
	}
	return row, true
}

// thresholdStatus maps IPMI's threshold state: past a non-critical line is a warning, past a
// critical or non-recoverable one is critical.
func thresholdStatus(st string) string {
	switch st {
	case "ok":
		return bmc.OK
	case "lnc", "unc":
		return bmc.Warning
	case "lcr", "ucr", "lnr", "unr":
		return bmc.Critical
	}
	return bmc.Unknown
}

// kindOf says what a sensor measures: by its unit first (a power meter is often typed as a
// current or "other" sensor), then by its sensor type.
func kindOf(s *types.Sensor) string {
	switch s.SensorUnit.BaseUnit {
	case types.SensorUnitType_DegreesC, types.SensorUnitType_DegreesF, types.SensorUnitType_DegreesK:
		return bmc.Temperature
	case types.SensorUnitType_Volts:
		return bmc.Voltage
	case types.SensorUnitType_Amps:
		return bmc.Current
	case types.SensorUnitType_Watts:
		return bmc.Power
	case types.SensorUnitType_RPM:
		return bmc.Fan
	}
	switch s.SensorType {
	case types.SensorTypeTemperature:
		return bmc.Temperature
	case types.SensorTypeVoltage:
		return bmc.Voltage
	case types.SensorTypeCurrent:
		return bmc.Current
	case types.SensorTypeFan:
		return bmc.Fan
	}
	return bmc.Other
}

// unitOf is the sensor's unit in the words the fact catalog uses.
func unitOf(s *types.Sensor, kind string) string {
	if s.SensorUnit.Percentage {
		return "percent"
	}
	switch s.SensorUnit.BaseUnit {
	case types.SensorUnitType_DegreesC:
		return "celsius"
	case types.SensorUnitType_DegreesF:
		return "fahrenheit"
	case types.SensorUnitType_DegreesK:
		return "kelvin"
	case types.SensorUnitType_Volts:
		return "volts"
	case types.SensorUnitType_Amps:
		return "amps"
	case types.SensorUnitType_Watts:
		return "watts"
	case types.SensorUnitType_RPM:
		return "rpm"
	case types.SensorUnitType_Unspecified:
		return ""
	}
	return strings.ToLower(s.SensorUnit.BaseUnit.String())
}

// watts is the power draw: DCMI where the BMC has it, else the one power sensor, else the
// power sensor named for the whole machine.
func watts(dcmi *float64, sensors []bmc.Sensor) *float64 {
	if dcmi != nil && *dcmi > 0 {
		return dcmi
	}
	var power []bmc.Sensor
	for _, s := range sensors {
		if s.Kind == bmc.Power && s.Value != nil {
			power = append(power, s)
		}
	}
	if len(power) == 1 {
		return power[0].Value
	}
	for _, s := range power {
		n := strings.ToLower(s.Name)
		for _, w := range []string{"total", "consum", "system", "sys pwr", "sys power"} {
			if strings.Contains(n, w) {
				return s.Value
			}
		}
	}
	return nil
}

// inlet is the inlet temperature: the sensor of the air inlet entity, else one named so.
func inlet(list []*types.Sensor) *float64 {
	ok := func(s *types.Sensor) bool {
		return s != nil && s.HasAnalogReading && s.ReadingAvailable && kindOf(s) == bmc.Temperature
	}
	// 0x37 is the air inlet entity of the IPMI spec; 0x40 is the one DCMI uses.
	for _, s := range list {
		if ok(s) && (s.EntityID == 0x37 || s.EntityID == 0x40) {
			return bmc.Float(s.Value)
		}
	}
	for _, words := range [][]string{{"inlet", "intake"}, {"ambient"}} {
		for _, s := range list {
			n := strings.ToLower(s.Name)
			for _, w := range words {
				if ok(s) && strings.Contains(n, w) {
					return bmc.Float(s.Value)
				}
			}
		}
	}
	return nil
}

// preInit is the last IPMI time stamp that counts from the BMC's start, not from 1970: the
// BMC logged it before its clock was set.
const preInit = 0x20000000

// selRows turns the event log into rows, newest first, the newest maxRows kept.
func selRows(list []*types.SEL, sensors []*types.Sensor) []map[string]any {
	events := selEvents(list, sensors)
	rows := make([]map[string]any, 0, len(events))
	for _, e := range events {
		rows = append(rows, e.Row())
	}
	return rows
}

// selEvents are the newest entries of a log that was read from its oldest end, the newest first.
func selEvents(list []*types.SEL, sensors []*types.Sensor) []bmc.Event {
	// Sensor names by number, for the sensor column; the log has only the number.
	names := map[uint8]string{}
	for _, s := range sensors {
		if s != nil && s.Name != "" {
			names[s.Number] = strings.TrimSpace(s.Name)
		}
	}
	events := make([]bmc.Event, 0, len(list))
	for _, sel := range list {
		if sel != nil {
			events = append(events, eventOf(sel, names))
		}
	}
	// Walked oldest first: reversed, then sorted by time, newest first; entries without a time
	// keep the newest-record-first order after the dated ones.
	slices.Reverse(events)
	sort.SliceStable(events, func(i, j int) bool { return events[i].Time.After(events[j].Time) })
	if len(events) > maxRows {
		events = events[:maxRows]
	}
	return events
}

// maxRows is how many log entries a full read keeps.
const maxRows = 200

// eventOf is one log entry as a row.
func eventOf(sel *types.SEL, names map[uint8]string) bmc.Event {
	e := bmc.Event{ID: strconv.Itoa(int(sel.RecordID)), Severity: "info"}
	switch {
	case sel.Standard != nil:
		st := sel.Standard
		e.Time = when(st.Timestamp)
		e.Message = st.EventString()
		if st.EventDir == types.EventDirDeassertion {
			// The condition cleared.
			e.Message += " (deasserted)"
		}
		e.Severity = severityOf(st.EventSeverity())
		e.Sensor = names[uint8(st.SensorNumber)]
		if e.Sensor == "" {
			e.Sensor = fmt.Sprintf("%s #0x%02x", st.SensorType.String(), uint8(st.SensorNumber))
		}
	case sel.OEMTimestamped != nil:
		e.Time = when(sel.OEMTimestamped.Timestamp)
		e.Message = fmt.Sprintf("OEM event (record type 0x%02x)", uint8(sel.RecordType))
	default:
		e.Message = fmt.Sprintf("OEM event (record type 0x%02x)", uint8(sel.RecordType))
	}
	return e
}

// when is an IPMI time stamp, zero when it is from before the BMC's clock was set.
func when(t time.Time) time.Time {
	if t.Unix() <= preInit {
		return time.Time{}
	}
	return t.UTC()
}

// severityOf maps the severity go-ipmi reads from the event.
func severityOf(s types.EventSeverity) string {
	switch s {
	case types.EventSeverityCritical:
		return bmc.Critical
	case types.EventSeverityWarning, types.EventSeverityDegraded, types.EventSeverityNonFatal:
		return bmc.Warning
	}
	return "info"
}
