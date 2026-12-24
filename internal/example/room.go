package example

import (
	"fmt"
	"math"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What the sensors of the example's rooms say: the unit in Hall A with its probes in the aisles, on the floor and
// at the door, and those that are plugged into the PDUs.

// probed is a reading of a sensor of the room, as the catalog has it.
func probed(name, probe, kind string, value any, unit, state string, limits ...any) row {
	r := sensor(name, kind, value, unit, limits...)
	r["probe"], r["state"] = probe, state
	return r
}

// roomState is what the sensor unit says. The cold aisle is as cool as what the cooling units give, and the hot
// one as warm as what they take back.
func (w *World) roomState(m machine, at time.Time, f map[string]any) {
	cold := round(20.4+1.1*wander(m.seed, ofInlet, at, 45*time.Minute)+0.7*day(at), 1)
	hot := round(33.1+2.4*wander(m.seed, ofInlet+1, at, 35*time.Minute)+0.9*day(at), 1)
	damp := math.Round(44 + 7*wander(m.seed, ofInlet+2, at, 4*time.Hour))
	f["env.sensors"] = []any{
		probed("Cold aisle temperature", "Cold aisle", "temperature", cold, "celsius", "", 10.0, 15.0, 27.0, 32.0),
		probed("Cold aisle humidity", "Cold aisle", "humidity", damp, "percent", "", 10.0, 20.0, 70.0, 80.0),
		probed("Hot aisle temperature", "Hot aisle", "temperature", hot, "celsius", "", nil, nil, 42.0, 48.0),
		// The same water in warmer air.
		probed("Hot aisle humidity", "Hot aisle", "humidity", math.Round(damp*0.47), "percent", ""),
		probed("Floor", "Floor", "water", nil, "", "dry"),
		probed("Ceiling", "Ceiling", "smoke", nil, "", "clear"),
		probed("Entrance", "Entrance", "door", nil, "", "closed"),
	}
}

// loads are the phase and the three breakers of a PDU, each breaker with a third of the outlets.
func loads(outlets []any, total float64) []any {
	part := func(name, kind string, watts, rated float64) row {
		amps := round(watts/volts/powerFactor, 2)
		status := "ok"
		switch {
		case amps >= rated:
			status = "critical"
		case amps >= 0.8*rated:
			status = "warning"
		}
		return row{"name": name, "kind": kind, "current_amps": amps, "rated_amps": rated, "load_percent": round(100*amps/rated, 1), "voltage": volts, "power_watts": round(watts, 1), "status": status}
	}
	out := []any{part("Phase 1", "phase", total, 32)}
	each := len(outlets) / 3
	for i := range 3 {
		watts := 0.0
		for _, o := range outlets[i*each : (i+1)*each] {
			watts += o.(row)["power_watts"].(float64)
		}
		out = append(out, part(fmt.Sprintf("Breaker %d", i+1), "breaker", watts, 20))
	}
	return out
}

// SNMPAnswers is what a machine of the example would answer to someone who looks around in it: who it is, and its
// readings as whole numbers in a tree of their own, as makers have them.
func (w *World) SNMPAnswers(d *model.Device, at time.Time) []collect.SNMPAnswer {
	res, err := w.Read(d, collect.SourceSNMP, collect.Full, at)
	if err != nil {
		return nil
	}
	f := res.Facts
	var out []collect.SNMPAnswer
	add := func(oid string, v any) { out = append(out, collect.SNMPAnswer{OID: oid, Value: v}) }
	const system = "1.3.6.1.2.1.1."
	add(system+"1.0", f["snmp.description"])
	add(system+"3.0", int(f["uptime.seconds"].(int64)*100))
	add(system+"5.0", d.Name)
	place, _ := f["snmp.location"].(string)
	add(system+"6.0", place)
	own := f["snmp.object_id"].(string) + "."
	for i, k := range []string{"system.product", "system.serial", "snmp.firmware"} {
		if s, ok := f[k].(string); ok {
			add(fmt.Sprintf("%s1.%d.0", own, i+1), s)
		}
	}
	// Tenths, as whole numbers are what SNMP has.
	tenths := func(v any) (int, bool) {
		n, ok := v.(float64)
		return int(math.Round(10 * n)), ok
	}
	for i, k := range []string{"pdu.power_watts", "pdu.current_amps", "ups.charge_pct", "ups.load_pct", "ups.output_watts", "ups.runtime_seconds", "cooling.supply_c", "cooling.return_c", "cooling.inlet_c", "cooling.fan_pct", "cooling.output_watts"} {
		if n, ok := tenths(f[k]); ok {
			add(fmt.Sprintf("%s2.%d.0", own, i+1), n)
		}
	}
	states := map[string]int{"on": 1, "off": 2, "ok": 1, "warning": 2, "critical": 3, "dry": 1, "wet": 2, "clear": 1, "smoke": 2, "closed": 1, "open": 2}
	for t, table := range []struct {
		fact    string
		columns []string
	}{
		{"pdu.outlets", []string{"name", "state", "current_amps", "power_watts"}},
		{"pdu.loads", []string{"name", "status", "current_amps", "rated_amps", "power_watts"}},
		{"env.sensors", []string{"name", "kind", "value", "state"}},
	} {
		rows, _ := f[table.fact].([]any)
		for i, r := range rows {
			for c, k := range table.columns {
				oid := fmt.Sprintf("%s%d.1.%d.%d", own, t+3, c+1, i+1)
				switch v := r.(row)[k].(type) {
				case float64:
					n, _ := tenths(v)
					add(oid, n)
				case string:
					if n, ok := states[v]; ok {
						add(oid, n)
					} else if v != "" {
						add(oid, v)
					}
				}
			}
		}
	}
	return out
}
