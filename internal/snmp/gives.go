package snmp

import (
	"cmp"
	"math"
	"strings"

	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// What the makers' lists have in common, whatever they call it: the loads of a PDU, and what sensors
// of the room say, whether they are plugged into a PDU or into a unit of their own.

// Kinds of a part of a PDU that carries a load.
const (
	// loadInput is a whole input: the cord, or one of several linked units.
	loadInput = "input"
	// loadPhase is a phase or a line of the input.
	loadPhase = "phase"
	// loadBreaker is what one breaker or fuse of the PDU watches: a bank, a circuit, a branch.
	loadBreaker = "breaker"
)

// load is what one part of a PDU carries. Of what a model does not measure there is nothing.
type load struct {
	name, kind                string
	amps, rated, volts, watts *float64
	// percent is how much of what it may carry it does, as the device says it; it is worked out from
	// the current and the rating where those are there.
	percent *float64
	// status is ok, warning, critical or unknown, as the device judges it by the limits set on it.
	status string
}

// setLoads stores the loads, in the order the device has them.
func (r *run) setLoads(list []load) {
	var rows []any
	seen := map[string]int{}
	for _, l := range list {
		if l.amps == nil && l.watts == nil && l.volts == nil && l.percent == nil {
			// A place for a breaker that this model does not have.
			continue
		}
		if l.rated != nil && *l.rated <= 0 {
			l.rated = nil
		}
		if l.rated != nil && l.amps != nil {
			p := 100 * *l.amps / *l.rated
			l.percent = &p
		}
		rows = append(rows, row{
			"name": uniq(seen, l.name), "kind": l.kind, "current_amps": opt(l.amps, 2), "rated_amps": opt(l.rated, 1), "load_percent": opt(l.percent, 1),
			"voltage": opt(l.volts, 1), "power_watts": opt(l.watts, 1), "status": cmp.Or(l.status, bmc.Unknown),
		})
	}
	r.setRows("pdu.loads", rows)
}

// greatest is the most that any part of a kind carries, in amps: the phase that trips first.
func greatest(list []load, kinds ...string) *float64 {
	var out *float64
	for _, k := range kinds {
		for _, l := range list {
			if l.kind == k && l.amps != nil {
				out = most(out, *l.amps)
			}
		}
		if out != nil {
			// The phases say it where they are measured, and the breakers only where they are not.
			return out
		}
	}
	return nil
}

// Kinds of what a sensor of the room tells.
const (
	roomTemperature = "temperature"
	roomHumidity    = "humidity"
	roomDewPoint    = "dew_point"
	roomAirflow     = "airflow"
	roomPressure    = "pressure"
	roomWater       = "water"
	roomSmoke       = "smoke"
	roomDoor        = "door"
	roomMotion      = "motion"
	roomVibration   = "vibration"
	roomContact     = "contact"
	roomOther       = "other"
)

// States of a sensor that knows only two.
const (
	stateDry      = "dry"
	stateWet      = "wet"
	stateClear    = "clear"
	stateSmoke    = "smoke"
	stateClosed   = "closed"
	stateOpen     = "open"
	stateQuiet    = "quiet"
	stateDetected = "detected"
	stateNormal   = "normal"
	stateAlarm    = "alarm"
)

// twoStates are the words of a kind of sensor for nothing to say and for what it is there to say.
var twoStates = map[string][2]string{
	roomWater: {stateDry, stateWet}, roomSmoke: {stateClear, stateSmoke}, roomDoor: {stateClosed, stateOpen},
	roomMotion: {stateQuiet, stateDetected}, roomVibration: {stateQuiet, stateDetected}, roomContact: {stateNormal, stateAlarm}, roomOther: {stateNormal, stateAlarm},
}

// roomUnits are the units that the kinds with a number have.
var roomUnits = map[string]string{roomTemperature: "celsius", roomHumidity: "percent", roomDewPoint: "celsius", roomPressure: "pascal"}

// probe is one reading of a sensor of the room.
type probe struct {
	bmc.Sensor
	// of is the sensor it is a reading of, by the name people gave it: one that measures the
	// temperature and the humidity has two readings.
	of string
	// state is the word of one that knows only two states.
	state string
}

// feels adds a reading with a number. of is the sensor's name, and more what is said after it where the
// sensor has several readings.
func (r *run) feels(of, more, kind string, v *float64, status string) *probe {
	if v == nil {
		return nil
	}
	x := *v
	return r.addProbe(probe{of: of, Sensor: bmc.Sensor{Name: named(of, more), Kind: kind, Unit: roomUnits[kind], Status: cmp.Or(status, bmc.Unknown), Value: &x}})
}

// finds adds a reading of a sensor that knows only two states; on is the one it is there to tell. Water
// and smoke are critical when there is any, whatever the device calls it, a door that is open is a state
// and no fault, and of the others the status is the device's.
func (r *run) finds(of, more, kind string, on bool, status string) *probe {
	words := twoStates[kind]
	p := probe{of: of, state: words[0], Sensor: bmc.Sensor{Name: named(of, more), Kind: kind, Status: bmc.OK}}
	if on {
		p.state = words[1]
		p.Status = cmp.Or(status, bmc.OK)
		if kind == roomWater || kind == roomSmoke {
			p.Status = bmc.Critical
		}
	}
	return r.addProbe(p)
}

// says adds a reading of a sensor that knows only two states and tells its state by a word. A word that is
// not known here is kept as it came, with nothing said of whether it is good.
func (r *run) says(of, more, kind, word, status string) *probe {
	if word = bmc.Clean(word); word == "" {
		return nil
	}
	if on, known := meant(word); known {
		return r.finds(of, more, kind, on, status)
	}
	return r.addProbe(probe{of: of, state: word, Sensor: bmc.Sensor{Name: named(of, more), Kind: kind, Status: bmc.Unknown}})
}

// meant is whether a word says that a sensor found what it is there to find, and whether the word is
// one of those known. The ones that say no come first: "no leak" has a leak in it.
func meant(word string) (on, known bool) {
	w := strings.ToLower(word)
	for _, no := range []string{"no ", "not ", "ok", "normal", "dry", "clear", "closed", "good", "inactive", "none"} {
		if strings.HasPrefix(w, no) || w == strings.TrimSpace(no) {
			return false, true
		}
	}
	for _, yes := range []string{"open", "wet", "flood", "leak", "water", "smoke", "alarm", "detect", "fault", "active", "triggered", "motion", "vibration"} {
		if strings.Contains(w, yes) {
			return true, true
		}
	}
	return false, false
}

// addProbe keeps a reading. The slice may move when it grows, so the pointer given back is for what is
// set at once.
func (r *run) addProbe(p probe) *probe {
	r.probes = append(r.probes, p)
	return &r.probes[len(r.probes)-1]
}

// named puts what a reading is of after the sensor's name.
func named(of, more string) string {
	if more == "" {
		return of
	}
	return of + " " + more
}

// limits sets the limits of a reading, those that are there.
func (p *probe) limits(lowCritical, lowWarning, highWarning, highCritical *float64) {
	if p == nil {
		return
	}
	p.LowerCritical, p.LowerWarning, p.UpperWarning, p.UpperCritical = lowCritical, lowWarning, highWarning, highCritical
	if p.Status == bmc.Unknown {
		// The device gives the limits and leaves it to who asks to hold the reading against them.
		p.Status = bmc.Judge(&p.Sensor)
	}
}

// setProbes stores the readings of the room, where there are any.
func (r *run) setProbes() {
	var rows []any
	seen := map[string]int{}
	for _, p := range r.probes {
		name := bmc.Clean(p.Name)
		if name == "" {
			name = p.Kind
		}
		at := row{"name": uniq(seen, name), "probe": bmc.Clean(p.of), "kind": p.Kind, "value": opt(p.Value, 2), "unit": p.Unit, "state": p.state, "status": p.Status}
		for k, v := range map[string]*float64{"lower_critical": p.LowerCritical, "lower_warning": p.LowerWarning, "upper_warning": p.UpperWarning, "upper_critical": p.UpperCritical} {
			at[k] = opt(v, 2)
		}
		rows = append(rows, at)
	}
	if len(rows) > 0 {
		r.res.Facts["env.sensors"] = rows
		delete(r.res.Missing, "env.sensors")
	}
}

// ptr is a number as something that is there.
func ptr(v float64) *float64 { return &v }

// tenths is how many decimals a number is sent with, as the power of ten to multiply it by.
func tenths(digits float64) float64 { return math.Pow10(-int(max(min(digits, 9), -9))) }
