package example

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
)

// What the switches and the PDUs say over SNMP: the ports and the addresses learned at them, and
// what is drawn at each outlet.

// volts is what the PDUs give, and powerFactor the share of the current that does work.
const volts, powerFactor = 230.0, 0.98

// pduOwnWatts is what a PDU draws itself.
const pduOwnWatts = 6.0

// plug puts an end of a power cable in the outlet at its other end.
func (w *World) plug(a, b end) {
	if w.kinds[a.device].kind == "pdu" {
		a, b = b, a
	}
	if w.outlets[b.device] == nil {
		w.outlets[b.device] = map[string]end{}
	}
	w.outlets[b.device][b.port] = a
}

// wire works out what no cable on record says. The machines of a rack draw from its PDUs whether
// someone wrote the power cables down or not: they are in the outlets from the first on. And the
// BMCs of each rack with servers are behind one port of the management switch.
func (w *World) wire(racks map[string][]string) {
	for rack, names := range racks {
		var pdus, machines []string
		for _, n := range names {
			switch w.kinds[n].kind {
			case "pdu":
				pdus = append(pdus, n)
			default:
				machines = append(machines, n)
			}
		}
		for i, p := range pdus {
			if w.outlets[p] != nil {
				continue
			}
			for k, n := range machines {
				w.plug(end{n, "PSU" + strconv.Itoa(i+1)}, end{p, strconv.Itoa(k + 1)})
			}
		}
		// A01 to A08, at ports 1 to 8.
		if n, err := strconv.Atoi(strings.TrimPrefix(rack, "A")); err == nil && strings.HasPrefix(rack, "A") {
			for _, name := range machines {
				if w.kinds[name].kind != "switch" {
					at := "Ethernet" + strconv.Itoa(n)
					w.behind[at] = append(w.behind[at], name)
				}
			}
		}
	}
}

// drawn is what the machine in an outlet draws there.
func (w *World) drawn(in end, at time.Time) float64 {
	m := w.kinds[in.device]
	all := m.watts(at)
	if m.off() {
		// The BMC runs on.
		all = 11
	}
	// A machine whose second supply is dead has all of it from the first.
	if m.name == deadPSU {
		if in.port == "PSU2" {
			return 0
		}
		return all
	}
	return all / 2
}

// overSNMP is a reading over SNMP.
func (w *World) overSNMP(m machine, d *model.Device, at time.Time, scope collect.Scope, res *collect.Result) {
	res.Facts = w.snmpState(m, at)
	f := res.Facts
	f["os.hostname"], _ = m.hostname()
	f["snmp.description"], f["snmp.object_id"] = "Linux "+m.name+" 6.8.0-79-generic x86_64", "1.3.6.1.4.1.8072.3.2.10"
	if !snmpOnly(m.kind) {
		// The ports are read every time, as their state is how the switch is doing.
		w.ports(m, d, f, res)
		delete(f, "net.routes")
	}
	if scope == collect.Status {
		delete(f, "lldp.neighbors")
		res.Neighbors = nil
	}
	firmware := ""
	switch m.kind {
	case "switch":
		firmware = "4.2"
		f["snmp.description"], f["snmp.object_id"] = "Example NOS 4.2, "+d.RecordedModel, "1.3.6.1.4.1.32473.1.1"
	case "pdu":
		firmware = "6.5.1"
		f["snmp.description"], f["snmp.object_id"] = "Example Power "+d.RecordedModel+", firmware 6.5.1", "1.3.6.1.4.1.32473.2.1"
	case "ups":
		firmware = "3.2.4"
		f["snmp.description"], f["snmp.object_id"] = "Example Power "+d.RecordedModel+", firmware 3.2.4", "1.3.6.1.4.1.32473.3.1"
	case "cooling":
		firmware = "2.0.7"
		f["snmp.description"], f["snmp.object_id"] = "Example Cooling "+d.RecordedModel+", firmware 2.0.7", "1.3.6.1.4.1.32473.4.1"
	}
	if m.kind == "other" {
		firmware = "2.3.0"
		f["snmp.description"], f["snmp.object_id"] = "Example Power "+d.RecordedModel+", firmware 2.3.0", "1.3.6.1.4.1.32473.6.1"
	}
	if m.kind == "sensor" {
		firmware = "1.8.2"
		f["snmp.description"], f["snmp.object_id"] = "Example Sensors "+d.RecordedModel+", firmware 1.8.2", "1.3.6.1.4.1.32473.5.1"
	}
	if d.RackName != "" {
		f["snmp.location"] = strings.TrimPrefix(d.RoomName+", "+d.RackName, ", ")
	}
	if scope == collect.Status || m.kind != "switch" && !snmpOnly(m.kind) {
		return
	}
	f["system.manufacturer"], f["system.product"], f["system.serial"], f["snmp.firmware"] = d.RecordedManufacturer, d.RecordedModel, m.seenSerial(d), firmware
	parts := []any{row{"name": "Chassis", "class": "chassis", "model": d.RecordedModel, "serial": m.seenSerial(d), "firmware": firmware}}
	if m.kind == "switch" {
		for i := range 2 {
			parts = append(parts, row{"name": "PSU " + strconv.Itoa(i+1), "class": "power_supply", "model": "EXP-550", "serial": m.serial("EP", int64(600+i)), "firmware": ""})
		}
		for _, p := range w.portsOf(m) {
			if uplink(p) {
				parts = append(parts, row{"name": p + " transceiver", "class": "port", "model": "EN-100G-SR4", "serial": m.serial("ET", int64(len(parts))), "firmware": ""})
			}
		}
		w.switchInventory(m, at, res)
	}
	f["snmp.parts"] = parts
}

// snmpState is how a switch, a PDU, a UPS, a cooling unit or a sensor unit is doing as its agent says.
func (w *World) snmpState(m machine, at time.Time) map[string]any {
	f := map[string]any{"uptime.seconds": int64(at.Sub(m.booted(at)).Seconds())}
	switch m.kind {
	case "pdu":
		w.pduState(m, at, f)
		return f
	case "ups":
		w.upsState(m, at, f)
		return f
	case "cooling":
		w.coolingState(m, at, f)
		return f
	case "sensor":
		w.roomState(m, at, f)
		return f
	case "other":
		watts := math.Round(w.siteWatts(at))
		// Three phases of 400 volts.
		f["pdu.power_watts"], f["pdu.current_amps"] = watts, round(watts/400/math.Sqrt(3)/powerFactor, 1)
		return f
	}
	// The traffic is the same as the system counts it.
	f["net.traffic"] = w.sshState(m, at)["net.traffic"]
	if m.kind != "switch" {
		return f
	}
	sensors := []any{
		sensor("Inlet Temperature", "temperature", round(m.inlet(at), 1), "celsius", nil, nil, 45.0, 55.0),
		sensor("ASIC Temperature", "temperature", round(m.inlet(at)+24+6*m.busy(at), 1), "celsius", nil, nil, 95.0, 105.0),
	}
	for i := range 4 {
		s := sensor("Fan "+strconv.Itoa(i+1), "fan", math.Round((8200+700*wander(m.seed, ofFan+int64(i), at, 6*time.Minute))/60)*60, "rpm", 2000.0, 3000.0)
		if m.name == stoppedFan && i == 2 {
			s["value"], s["status"] = 0.0, "critical"
		}
		sensors = append(sensors, s)
	}
	half := m.watts(at) / 2
	for i := range 2 {
		sensors = append(sensors, sensor("PSU "+strconv.Itoa(i+1)+" Power", "power", round(half+4*wander(m.seed, ofFan+int64(30+i), at, 6*time.Minute), 0), "watts"))
	}
	f["snmp.sensors"] = sensors
	return f
}

// pduState is what a PDU measures.
func (w *World) pduState(m machine, at time.Time, f map[string]any) {
	total := pduOwnWatts
	outlets := make([]any, exampleOutlets)
	for i := range outlets {
		name := strconv.Itoa(i + 1)
		watts := 0.0
		in, used := w.outlets[m.name][name]
		if used {
			watts = w.drawn(in, at)
		}
		state := "on"
		if w.outletOff(m.name, name, at) {
			// Off, it gives nothing.
			state, watts = "off", 0
		}
		total += watts
		outlets[i] = row{"outlet": name, "name": in.device, "state": state, "current_amps": round(watts/volts/powerFactor, 2), "power_watts": round(watts, 1)}
	}
	amps := round(total/volts/powerFactor, 2)
	f["pdu.outlets"], f["pdu.power_watts"], f["pdu.current_amps"] = outlets, round(total, 1), amps
	f["pdu.loads"] = loads(outlets, total)
	f["env.sensors"] = []any{
		probed("Rack temperature", "Rack", "temperature", round(m.inlet(at)+7, 1), "celsius", "", nil, nil, 45.0, 50.0),
		probed("Rack humidity", "Rack", "humidity", math.Round(41+8*wander(m.seed, ofInlet+50, at, 3*time.Hour)), "percent", "", 10.0, 20.0, 80.0, 90.0),
	}
}

// switchInventory is what a switch knows beside its ports: the VLANs, and the addresses it has
// learned.
func (w *World) switchInventory(m machine, at time.Time, res *collect.Result) {
	f := res.Facts
	var ports, vlans []any
	access := int64(100)
	if m.name == managementSwitch {
		access = 10
	}
	macs := map[string][]string{}
	learn := func(port string, from machine, i int64) {
		if !from.off() || i == 99 {
			macs[port] = append(macs[port], from.mac(i))
		}
	}
	others := 0
	for n, o := range w.kinds {
		// Every machine that talks through this switch is also learned by way of its uplinks.
		if _, mine := w.peers[m.name]; mine && n != m.name && o.kind != "switch" && !snmpOnly(o.kind) && !o.off() {
			others++
		}
	}
	for _, p := range f["net.interfaces"].([]any) {
		name := p.(row)["name"].(string)
		to, wired := w.peers[m.name][name]
		other := w.kinds[to.device]
		alias := ""
		if wired && !w.down(m, name) {
			alias = to.device
			switch {
			case to.port == bmcPort:
				alias += " BMC"
				learn(name, other, 99)
			case other.kind == "switch":
			case other.name == wrongCable:
				// Its cable is in another port than the one on record.
				alias = ""
				learn("Ethernet15", other, 0)
			default:
				learn(name, other, 0)
			}
		}
		if m.name == managementSwitch {
			for _, n := range w.behind[name] {
				learn(name, w.kinds[n], 99)
			}
		}
		ports = append(ports, row{"port": name, "alias": alias, "admin_state": "up", "last_change": m.booted(at).Add(time.Duration(40+len(name)) * time.Second).UTC().Format(time.RFC3339)})
		if uplink(name) || other.kind == "switch" {
			vlans = append(vlans, row{"port": name, "vlan": nil, "tagged": "10,100"})
		} else {
			vlans = append(vlans, row{"port": name, "vlan": access, "tagged": ""})
		}
	}
	f["switch.ports"], f["switch.port_vlans"] = ports, vlans
	f["switch.vlans"] = []any{row{"vlan": 10, "name": "mgmt"}, row{"vlan": 100, "name": "hosts"}}
	counts := []any{}
	for _, p := range w.portsOf(m) {
		list, vlan := macs[p], strconv.FormatInt(access, 10)
		if w.kinds[w.peers[m.name][p].device].kind == "switch" && !w.down(m, p) {
			// The way to everything else: too many to say which is there.
			counts = append(counts, row{"port": p, "macs": others, "vlans": "10,100"})
			continue
		}
		if len(list) == 0 {
			continue
		}
		slices.Sort(list)
		counts = append(counts, row{"port": p, "macs": len(list), "vlans": vlan})
		for _, mac := range list {
			res.MACs = append(res.MACs, model.ObservedMAC{Port: p, MAC: mac, VLAN: access})
		}
	}
	f["switch.macs"] = counts
	if m.name != managementSwitch {
		return
	}
	// The management switch gives power over Ethernet, and nothing here takes any.
	var poe []any
	for i := range 24 {
		poe = append(poe, row{"port": fmt.Sprintf("Ethernet%d", i+1), "state": "searching", "class": nil})
	}
	f["switch.poe"], f["switch.poe_watts"], f["switch.poe_budget_watts"] = poe, 0.0, 370.0
}
