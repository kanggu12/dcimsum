package example

import (
	"math"
	"slices"
	"strings"
	"time"
)

// What the UPSes and the cooling units of the example say over SNMP, as UPS-MIB and an APC
// in-row unit would: they carry and take away what the racks draw.

// plantKinds are the kinds that, like a PDU, answer over SNMP only. The one of no kind of its own is the main meter.
var plantKinds = []string{"pdu", "ups", "cooling", "sensor", "other"}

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

// upsYield is how much of what a UPS takes comes out of it again.
const upsYield = 0.955

// Drew is what all the machines drew at a time.
func (w *World) Drew(at time.Time) float64 {
	if w.rest != nil {
		w.rest()
	}
	total := 0.0
	for _, m := range w.kinds {
		// A PDU, a UPS and the like have no draw of their own here.
		total += m.watts(at)
	}
	return total
}

// siteWatts is what the meter of the main switchboard says: what the machines draw, what is lost in the UPSes, what
// moves their heat out, which is more in the warm months and in the afternoon, and the lights.
func (w *World) siteWatts(at time.Time) float64 {
	machines := w.Drew(at)
	// The warmest days are at the end of July.
	season := math.Cos((float64(at.UTC().YearDay()) - 208) / 365 * 2 * math.Pi)
	return machines/upsYield + machines*(0.235+0.055*season+0.012*day(at)) + 1650
}

// Bill is a month of the electricity bill of the example's site.
type Bill struct {
	Month     string
	KWh, Cost float64
	Note      string
}

// Price, Currency and Carbon are what the example pays for a kilowatt-hour, and the grams of carbon dioxide of one.
const (
	Price    = "0.17"
	Currency = "USD"
	Carbon   = "385"
)

// Bills are the bills of the last eleven months that are over, by the calendar of now: what the main meter would have
// said over each of them, at the prices of the day.
func (w *World) Bills(now time.Time) []Bill {
	var out []Bill
	for back := 11; back > 0; back-- {
		begin := time.Date(now.Year(), now.Month()-time.Month(back), 1, 0, 0, 0, 0, now.Location())
		end := begin.AddDate(0, 1, 0)
		sum, n := 0.0, 0.0
		// Every 18 hours goes through all the times of the day.
		for at := begin; at.Before(end); at = at.Add(18 * time.Hour) {
			sum, n = sum+w.siteWatts(at), n+1
		}
		kwh := math.Round(sum / n * end.Sub(begin).Hours() / 1000)
		// Up to a cent more or less than the price of the settings.
		price := 0.17 + 0.02*(unit(seedOf(mainMeter), ofInlet, begin.Unix())-0.5)
		out = append(out, Bill{Month: begin.Format("2006-01"), KWh: kwh, Cost: round(kwh*price, 2), Note: "Invoice " + begin.Format("2006-01")})
	}
	return out
}

// mainMeter is the meter of the main switchboard. A meter is no kind of its own: it says what goes through it, as a PDU does.
const mainMeter = "main-meter"

// MainMeter is its name.
func (w *World) MainMeter() string { return mainMeter }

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
	f["ups.input_volts"], f["ups.input_watts"] = math.Min(in(60), math.Min(in(61), in(62))), math.Round(watts/upsYield)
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
		// With the mains gone nothing goes in.
		f["ups.input_watts"] = 0.0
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
