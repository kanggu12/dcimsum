package example

import (
	"math"
	"slices"
	"strings"
	"time"
)

// What the UPSes and the cooling units of the example say over SNMP, as UPS-MIB and an APC
// in-row unit would: they carry and take away what the racks draw.

// plantKinds are the kinds that, like a PDU, answer over SNMP only.
var plantKinds = []string{"pdu", "ups", "cooling", "sensor"}

// snmpOnly tells whether a machine of a kind answers over SNMP only.
func snmpOnly(kind string) bool { return slices.Contains(plantKinds, kind) }

// The UPSes give 120 kW each, and their batteries last ten minutes at that.
const upsRatedW, upsFullMinutes = 120000.0, 10.0

// cloggedFilter is the cooling unit whose air filter wants changing: an alarm that waits for
// someone, as it does in a real hall.
const cloggedFilter = "crah-2"

// sideWatts is what the PDUs of one side draw, the side being the last letter of their names:
// ups-a feeds the PDUs that end in -a, as the example's panels have it.
func (w *World) sideWatts(side string, at time.Time) float64 {
	total := 0.0
	for name, m := range w.kinds {
		if m.kind == "pdu" && strings.HasSuffix(name, "-"+side) {
			total += w.pduWatts(name, at)
		}
	}
	return total
}

// pduWatts is what a PDU draws: itself and what is in its outlets.
func (w *World) pduWatts(name string, at time.Time) float64 {
	total := pduOwnWatts
	for _, in := range w.outlets[name] {
		total += w.drawn(in, at)
	}
	return total
}

// upsState is what a UPS says: on the utility, its battery full, and as long left on it as its load
// allows.
func (w *World) upsState(m machine, at time.Time, f map[string]any) {
	side := m.name[strings.LastIndex(m.name, "-")+1:]
	watts := w.sideWatts(side, at)
	load := watts / upsRatedW
	// A battery lasts longer than in proportion at a light load; an hour and a half at most.
	minutes := math.Min(90, upsFullMinutes*math.Pow(1/math.Max(load, 0.05), 1.15))
	in := func(n int64) float64 { return round(229+3*wander(m.seed, ofInlet+n, at, 40*time.Minute), 0) }
	f["ups.output_source"], f["ups.on_battery"], f["ups.battery_status"] = "normal", false, "normal"
	f["ups.seconds_on_battery"], f["ups.runtime_seconds"], f["ups.charge_pct"] = int64(0), math.Round(minutes)*60, 100.0
	f["ups.alarms"] = int64(0)
	f["ups.input_volts"] = math.Min(in(60), math.Min(in(61), in(62)))
	f["ups.output_volts"], f["ups.output_watts"], f["ups.load_pct"] = 230.0, math.Round(watts), math.Round(load*100)
	f["ups.temperature_c"], f["ups.battery_replace"], f["ups.self_test"] = round(24+2*wander(m.seed, ofInlet+63, at, 3*time.Hour), 1), false, "passed"
}

// The mains of one side of the example were gone for a while last night: its UPS ran on its battery,
// which was full again some hours later.
const (
	outageUPS    = "ups-b"
	outageAgo    = 9 * time.Hour
	outageLasted = 25 * time.Minute
	outageFull   = 3 * time.Hour
)

// outage puts that into what a UPS said so long ago. It is of the past alone: what the UPS says when it
// is read is that all is well.
func outage(name string, ago time.Duration, f map[string]any) {
	in := outageAgo - ago
	if name != outageUPS || in < 0 || in > outageLasted+outageFull {
		return
	}
	// It gave a third of its charge.
	const taken = 34.0
	charge := 100 - taken*float64(in)/float64(outageLasted)
	if in < outageLasted {
		f["ups.on_battery"], f["ups.output_source"], f["ups.seconds_on_battery"], f["ups.input_volts"] = true, "battery", in.Seconds(), 0.0
	} else {
		charge = 100 - taken*(1-float64(in-outageLasted)/float64(outageFull))
	}
	f["ups.charge_pct"] = math.Round(charge)
	if s, ok := f["ups.runtime_seconds"].(float64); ok {
		f["ups.runtime_seconds"] = math.Round(s*charge/100/60) * 60
	}
}

// coolingState is what a cooling unit says: the air it gives and takes back, and the heat of its
// share of the room.
func (w *World) coolingState(m machine, at time.Time, f map[string]any) {
	heat := 0.0
	switch m.name {
	case "inrow-1":
		// The racks of Hall B have no PDUs that measure: a steady load of a few kilowatts.
		heat = 7400 + 900*wander(m.seed, ofFan, at, 50*time.Minute)
	default:
		// The CRAHs of Hall A share what both sides of it draw.
		heat = (w.sideWatts("a", at) + w.sideWatts("b", at)) / 2
	}
	supply := 18.2 + 0.8*wander(m.seed, ofInlet, at, 25*time.Minute)
	f["cooling.mode"] = "on"
	f["cooling.supply_c"] = round(supply, 1)
	f["cooling.inlet_c"] = round(supply+3.1+0.6*day(at), 1)
	f["cooling.return_c"] = round(supply+11+2*wander(m.seed, ofInlet+70, at, 30*time.Minute), 1)
	f["cooling.fan_pct"] = round(48+30*math.Min(1, heat/60000)+4*wander(m.seed, ofFan+70, at, 20*time.Minute), 1)
	f["cooling.output_watts"] = math.Round(heat/100) * 100
	f["cooling.leak"], f["cooling.humidity_pct"] = false, math.Round(38+6*wander(m.seed, ofInlet+71, at, 4*time.Hour))
	alarms := []any{}
	if m.name == cloggedFilter {
		alarms = append(alarms, row{"alarm": "Air filter clogged", "code": int64(1201)})
	}
	f["cooling.alarms"] = alarms
}
