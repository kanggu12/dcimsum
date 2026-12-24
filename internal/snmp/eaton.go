package snmp

import (
	"cmp"
	"fmt"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw/bmc"
)

// Eaton's ePDUs of the third generation and later (EATON-EPDU-MIB, enterprise 534.6.6.7). Several units
// linked by their network ports answer as one, each with the number it has in the chain, 0 for the
// first; every row begins with that number. Amps and volts are in thousandths, and less than 0 says that
// a value is not there.

const (
	epdu = ".1.3.6.1.4.1.534.6.6.7."

	// unitTable: 2 productName, 3 partNumber, 4 serialNumber, 5 firmwareVersion, 9 temperatureScale
	// (celsius(0), fahrenheit(1)).
	epduUnit = epdu + "1.2.1."
	// inputVoltageTable: 2 which line, 3 the voltage. inputCurrentTable: 2 which wire (singlePhase(1),
	// neutral(2), phase1(3) to phase3(5)), 3 the rating, 4 the current, 5 its state, 12 the name of the
	// phase. inputPowerTable: 2 which phase, 4 the watts. inputTotalPowerTable: 4 the watts of all.
	epduVolts = epdu + "3.2.1."
	epduAmps  = epdu + "3.3.1."
	epduWatts = epdu + "3.4.1."
	epduTotal = epdu + "3.5.1."
	// groupTable: 3 groupName, 4 groupType, of which 1 to 3 are breakers, 5 groupBreakerStatus
	// (breakerOn(1), breakerOff(2)). groupCurrentTable: 2 the rating, 3 the current, 4 its state.
	// groupPowerTable: 3 the watts.
	epduGroup      = epdu + "5.1.1."
	epduGroupAmps  = epdu + "5.4.1."
	epduGroupWatts = epdu + "5.5.1."
	// outletTable: 2 outletID, 3 outletName, 6 outletDesignator, which is what is printed at it.
	// outletCurrentTable: 3 the current. outletPowerTable: 3 the watts. outletControlTable: 2 the state.
	epduOutlet      = epdu + "6.1.1."
	epduOutletAmps  = epdu + "6.4.1."
	epduOutletWatts = epdu + "6.5.1."
	epduControl     = epdu + "6.6.1."
	// temperatureTable, humidityTable and contactTable: 2 the name, 3 whether the probe is there
	// (connected(1)), 4 the value, 5 its state.
	epduTemperature = epdu + "7.1.1."
	epduHumidity    = epdu + "7.2.1."
	epduContact     = epdu + "7.3.1."
)

// epduStates are the words for the state of a value: good(0), lowWarning(1), lowCritical(2),
// highWarning(3), highCritical(4).
var epduStates = map[int64]string{0: bmc.OK, 1: bmc.Warning, 2: bmc.Critical, 3: bmc.Warning, 4: bmc.Critical}

// epduLoads are those words for a current, of which too little is no fault: nothing trips by it.
var epduLoads = map[int64]string{0: bmc.OK, 1: bmc.OK, 2: bmc.OK, 3: bmc.Warning, 4: bmc.Critical}

// eatonPDU reads an ePDU, and tells whether this is one.
func (r *run) eatonPDU() (bool, error) {
	if err := r.look(epduAmps, epduUnit, epduVolts, epduWatts, epduTotal, epduGroup, epduGroupAmps, epduGroupWatts, epduTemperature, epduHumidity, epduContact, epduOutlet, epduOutletAmps, epduOutletWatts, epduControl); err != nil {
		return false, err
	}
	amps, err := r.grid(epduAmps, 4, still(2), still(3), 5, still(12))
	if err != nil || len(amps) == 0 {
		return false, err
	}
	units, err := r.grid(epduUnit, still(4), still(2), still(3), still(5), still(9))
	if err != nil {
		return true, err
	}
	// unit is what a unit is called: by its place in the chain, counted from 1 as people do, and nothing
	// when it is alone.
	unit := func(c *cells) string {
		if len(units) < 2 {
			return ""
		}
		return fmt.Sprintf("Unit %d ", c.ix[0]+1)
	}
	volts, err := r.grid(epduVolts, 3)
	if err != nil {
		return true, err
	}
	phases, err := r.grid(epduWatts, 4)
	if err != nil {
		return true, err
	}
	totals, err := r.grid(epduTotal, 4)
	if err != nil {
		return true, err
	}
	var watts *float64
	for _, t := range totals {
		if w := t.amount(4, 1); w != nil {
			watts = plus(watts, *w)
		}
	}
	if watts == nil {
		// Older firmware has the phases and no total.
		for _, p := range phases {
			if w := p.amount(4, 1); w != nil {
				watts = plus(watts, *w)
			}
		}
	}
	var loads []load
	atVolts, atWatts := byNumber(volts), byNumber(phases)
	for _, a := range amps {
		if a.state(2) == 2 {
			// The neutral, which no breaker watches.
			continue
		}
		loads = append(loads, load{
			name: unit(a) + cmp.Or(a.text(12), fmt.Sprintf("L%d", a.ix[len(a.ix)-1])), kind: loadPhase, amps: a.amount(4, 0.001), rated: a.amount(3, 0.001),
			volts: atVolts[join(a.ix)].amount(3, 0.001), watts: atWatts[join(a.ix)].amount(4, 1), status: epduLoads[a.state(5)],
		})
	}
	groups, err := r.grid(epduGroup, still(4), still(3))
	if err != nil {
		return true, err
	}
	if len(groups) > 0 {
		current, err := r.grid(epduGroupAmps, 3, still(2), 4)
		if err != nil {
			return true, err
		}
		power, err := r.grid(epduGroupWatts, 3)
		if err != nil {
			return true, err
		}
		atAmps, atPower := byNumber(current), byNumber(power)
		for _, g := range groups {
			// The other kinds are outlets that someone put together, which nothing trips for.
			if t := g.state(4); t < 1 || t > 3 {
				continue
			}
			a := atAmps[join(g.ix)]
			loads = append(loads, load{
				name: unit(g) + cmp.Or(g.text(3), fmt.Sprintf("Breaker %d", g.ix[len(g.ix)-1])), kind: loadBreaker, amps: a.amount(3, 0.001), rated: a.amount(2, 0.001),
				watts: atPower[join(g.ix)].amount(3, 1), status: epduLoads[a.state(4)],
			})
		}
	}
	r.setLoads(loads)
	r.total(watts, greatest(loads, loadPhase, loadBreaker))
	if r.t.Scope != collect.Status && len(units) > 0 {
		r.identify("Eaton", cmp.Or(units[0].text(3), units[0].text(2)), units[0].text(4), units[0].text(5))
	}
	if err := r.eatonProbes(units, unit); err != nil {
		return true, err
	}
	return true, r.eatonOutlets(unit)
}

// eatonProbes reads what is plugged into the PDU for the room.
func (r *run) eatonProbes(units []*cells, unit func(*cells) string) error {
	fahrenheit := map[uint32]bool{}
	for _, u := range units {
		fahrenheit[u.ix[0]] = u.state(9) == 1
	}
	name := func(c *cells, what string) string {
		return unit(c) + cmp.Or(c.text(2), fmt.Sprintf("%s %d", what, c.ix[len(c.ix)-1]))
	}
	temperatures, err := r.grid(epduTemperature, 4, still(2), 3, 5)
	if err != nil {
		return err
	}
	for _, t := range temperatures {
		if t.state(3) == 1 {
			r.feels(name(t, "Probe"), "temperature", roomTemperature, celsius(t.signed(4, 0.1), fahrenheit[t.ix[0]]), epduStates[t.state(5)])
		}
	}
	humidities, err := r.grid(epduHumidity, 4, still(2), 3, 5)
	if err != nil {
		return err
	}
	for _, h := range humidities {
		if h.state(3) == 1 {
			r.feels(name(h, "Probe"), "humidity", roomHumidity, h.amount(4, 0.1), epduStates[h.state(5)])
		}
	}
	contacts, err := r.grid(epduContact, 4, still(2), 3)
	if err != nil {
		return err
	}
	for _, c := range contacts {
		// contactOpen(0), contactClosed(1). Which of the two is the good one is for whoever wired it, and
		// the PDU does not know.
		if s := c.state(4); c.state(3) != 0 && (s == 0 || s == 1) {
			p := r.finds(name(c, "Contact"), "", roomContact, false, "")
			p.state, p.Status = map[int64]string{0: stateOpen, 1: stateClosed}[s], bmc.Unknown
		}
	}
	return nil
}

// eatonOutlets reads the outlets.
func (r *run) eatonOutlets(unit func(*cells) string) error {
	list, err := r.grid(epduOutlet, still(3), still(2), still(6))
	if err != nil || len(list) == 0 {
		return err
	}
	amps, err := r.grid(epduOutletAmps, 3)
	if err != nil {
		return err
	}
	watts, err := r.grid(epduOutletWatts, 3)
	if err != nil {
		return err
	}
	states, err := r.grid(epduControl, 2)
	if err != nil {
		return err
	}
	atAmps, atWatts, atStates := byNumber(amps), byNumber(watts), byNumber(states)
	var out []*outlet
	for _, c := range list {
		k := join(c.ix)
		// off(0), on(1), pendingOff(2), pendingOn(3): one that is about to be switched is as it was.
		out = append(out, &outlet{number: unit(c) + epduOutletName(c), name: c.text(3), state: map[int64]string{0: "off", 1: "on", 2: "on", 3: "off"}[atStates[k].state(2)],
			amps: atAmps[k].amount(3, 0.001), watts: atWatts[k].amount(3, 1)})
	}
	r.outlets(out)
	return nil
}

// epduOutletName is what is printed at an outlet (A1), or its number on a unit that does not say.
func epduOutletName(c *cells) string {
	return cmp.Or(c.text(6), c.text(2), fmt.Sprint(c.ix[len(c.ix)-1]))
}
