package importer

// The power chain of an openDCIM: its power panels, the sources at the tops of their chains, and a
// circuit for each breaker a PDU is on.
//
//   - A panel is a panel, in the room openDCIM draws it in: the zone of its data center's drawing it
//     is drawn in, else the room of the PDUs on it (where most of them are), else its data center's
//     only room. Its voltage and its main breaker come over; it has three phases, as openDCIM takes a
//     panel's voltage to be the one between two phases.
//   - openDCIM makes a panel with no parent panel the source of the panels under it. Such a panel
//     that feeds others is a source here as well, by its label (and a panel fed by it, when a PDU
//     is on a breaker of its own or it is drawn), and every panel under it, however
//     far down, is fed by it: dcimsum has no panel between a source and a panel, and a note says
//     which panel openDCIM has in between. openDCIM does not say whether the top of a chain is a UPS
//     or the utility's feed; it comes over as the utility's feed, and a note says so.
//   - A PDU's breaker is a circuit of its panel, named as openDCIM names the breaker: its first pole
//     and the others its size spans, 1-3-5 on a panel numbered odd and even, 1-2-3 on one numbered in
//     sequence. Its voltage and phases are those of the breaker (as the PDU's own are), its current
//     the PDU's input current. PDUs on one breaker share the circuit. A PDU's second feed is a
//     circuit too, without the PDU: dcimsum puts a PDU on one circuit.

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// odRoom is a room of a site, by their names.
type odRoom struct{ site, room string }

// odCircuitKey is a circuit by the openDCIM id of its panel and its name without case.
type odCircuitKey struct {
	panel int64
	name  string
}

// panelKey names an openDCIM power panel in a problem or a note.
func panelKey(p odPanel) string {
	if p.PanelLabel.s() == "" {
		return fmt.Sprintf("power panel (id %d)", p.PanelID.int())
	}
	return fmt.Sprintf("power panel %s (id %d)", p.PanelLabel.s(), p.PanelID.int())
}

// power carries the chain over, after the devices: a panel's room may be that of its PDUs.
func (c *odConverter) power() {
	panels := sortedBy(c.in.panels, func(p odPanel) int64 { return p.PanelID.int() })
	// The carried PDUs, in the order of their ids, and the rooms of those on each panel.
	var pdus []odDevice
	rooms := map[int64][]odRoom{}
	for _, v := range sortedBy(c.in.devices, func(v odDevice) int64 { return v.DeviceID.int() }) {
		id := v.DeviceID.int()
		if _, ok := c.devName[id]; !ok || c.devKind[id] != "pdu" {
			continue
		}
		pdus = append(pdus, v)
		if at, ok := c.devPlace[id]; ok {
			for _, p := range []int64{v.PanelID.int(), v.PanelID2.int()} {
				if p > 0 {
					rooms[p] = append(rooms[p], at)
				}
			}
		}
	}
	// The panels that feed another, which openDCIM lists as their parent.
	feeds := map[int64]bool{}
	for _, p := range panels {
		if parent := p.ParentPanelID.int(); parent > 0 && parent != p.PanelID.int() {
			feeds[parent] = true
		}
	}
	sources := c.powerSources(panels, feeds)
	placed := c.powerPanels(panels, feeds, sources, rooms)
	c.powerCircuits(pdus, placed)
}

// top is the panel at the top of a panel's chain, its parents followed as far as openDCIM lists
// them. A chain that comes round to itself stops before it would.
func (c *odConverter) top(p odPanel) odPanel {
	seen := map[int64]bool{p.PanelID.int(): true}
	for {
		parent, ok := c.panels[p.ParentPanelID.int()]
		if !ok || seen[parent.PanelID.int()] {
			return p
		}
		seen[parent.PanelID.int()] = true
		p = parent
	}
}

// powerSources makes a source of each panel at the top of a chain that feeds another. The answer is
// each source's name by the id of its panel.
func (c *odConverter) powerSources(panels []odPanel, feeds map[int64]bool) map[int64]string {
	names := map[int64]string{}
	taken := map[string]int64{}
	for _, p := range panels {
		id, name := p.PanelID.int(), p.PanelLabel.s()
		// A panel with no label says so as a panel; one under another is no top.
		if !feeds[id] || name == "" || c.top(p).PanelID.int() != id {
			continue
		}
		if other, ok := taken[strings.ToLower(name)]; ok {
			c.note(panelKey(p), "source_same_name", Values{"id": other}, fmt.Sprintf("panel id %d heads another chain under the same label, and the names of sources are unique in dcimsum; the panels under this one are fed by no source here", other))
			continue
		}
		taken[strings.ToLower(name)] = id
		names[id] = name
		c.doc.PowerSources = append(c.doc.PowerSources, PowerSource{Name: name, Kind: "utility"})
		c.note(panelKey(p), "top_panel", nil, "openDCIM makes it the source of the panels under it and does not say whether it is a UPS or the utility's feed; it is a source here as well, the utility's feed")
	}
	return names
}

// powerPanels carries the panels over, each in its room and fed by the source at the top of its
// chain. The answer is each carried panel by its openDCIM id.
func (c *odConverter) powerPanels(panels []odPanel, feeds map[int64]bool, sources map[int64]string, rooms map[int64][]odRoom) map[int64]PowerPanel {
	placed := map[int64]PowerPanel{}
	taken := map[string]int64{}
	for _, p := range panels {
		id, key, name := p.PanelID.int(), panelKey(p), p.PanelLabel.s()
		if name == "" {
			c.problem(key, "PanelLabel", "invalid", "it has no label, and dcimsum knows panels by name; label it in openDCIM")
			continue
		}
		at, ok := c.panelRoom(p, rooms[id], key)
		if !ok {
			// One that only feeds other panels is their source, which hangs in no room here.
			if !feeds[id] {
				c.problem(key, "MapDataCenterID", "invalid", "it is on the drawing of no carried data center and no PDU carried over is on it, so the room it hangs in is not known; put it on the drawing of its data center in openDCIM")
			}
			continue
		}
		k := strings.ToLower(at.site + "/" + at.room + "/" + name)
		if other, ok := taken[k]; ok {
			c.problem(key, "PanelLabel", "taken", fmt.Sprintf("panel id %d has the same label and hangs in the same room, %s, and the names of panels are unique in a room in dcimsum; rename one of them in openDCIM", other, at.room))
			continue
		}
		taken[k] = id
		out := PowerPanel{Site: at.site, Room: at.room, Name: name, Phases: 3}
		if v := p.PanelVoltage.int(); v >= 1 && v <= 1000 {
			out.Volts = &v
		}
		if a := p.MainBreakerSize.int(); a >= 1 && a <= 10000 {
			out.Amps = &a
		}
		// A top panel with breakers of its own is a panel as well, fed by the source it is.
		out.Source = sources[id]
		if t := c.top(p); t.PanelID.int() != id {
			out.Source = sources[t.PanelID.int()]
			parent := c.panels[p.ParentPanelID.int()]
			if out.Source != "" && parent.PanelID.int() != t.PanelID.int() {
				c.note(key, "panel_chain", Values{"panel": parent.PanelLabel.s(), "source": out.Source}, fmt.Sprintf("openDCIM has it under panel %s (id %d); dcimsum keeps what feeds a panel at the top of its chain, so it is fed by %s", parent.PanelLabel.s(), parent.PanelID.int(), out.Source))
			}
			if b := p.ParentBreakerName.s(); b != "" {
				c.note(key, "panel_breaker", Values{"breaker": b, "panel": parent.PanelLabel.s()}, fmt.Sprintf("openDCIM has it on breaker %s of panel %s; dcimsum keeps no breaker between panels", b, parent.PanelLabel.s()))
			}
		}
		c.doc.PowerPanels = append(c.doc.PowerPanels, out)
		placed[id] = out
	}
	return placed
}

// panelRoom is the room a panel hangs in: the zone of its data center's drawing it is drawn in, else
// the room most of the PDUs on it are in (of that data center, when it is drawn in one), else the
// only room of the data center it is drawn in.
func (c *odConverter) panelRoom(p odPanel, pdus []odRoom, key string) (odRoom, bool) {
	dc := p.MapDataCenterID.int()
	site, drawnIn := c.dcName[dc]
	if drawnIn && p.MapX2 > p.MapX1 && p.MapY2 > p.MapY1 {
		x, y := float64(p.MapX1+p.MapX2)/2, float64(p.MapY1+p.MapY2)/2
		for _, z := range sortedBy(c.in.zones, func(v odZone) int64 { return v.ZoneID.int() }) {
			id := z.ZoneID.int()
			if c.zoneDC[id] != dc || z.MapX2 <= z.MapX1 || z.MapY2 <= z.MapY1 {
				continue
			}
			if x >= float64(z.MapX1) && x <= float64(z.MapX2) && y >= float64(z.MapY1) && y <= float64(z.MapY2) {
				return odRoom{site, c.zoneRoom[id]}, true
			}
		}
	}
	count := map[odRoom]int{}
	for _, r := range pdus {
		if !drawnIn || r.site == site {
			count[r]++
		}
	}
	if len(count) > 0 {
		at := make([]odRoom, 0, len(count))
		for r := range count {
			at = append(at, r)
		}
		// The most PDUs first; between rooms of as many, the first by name, so that two reads agree.
		sort.Slice(at, func(i, j int) bool {
			if count[at[i]] != count[at[j]] {
				return count[at[i]] > count[at[j]]
			}
			return at[i].site+"/"+at[i].room < at[j].site+"/"+at[j].room
		})
		if len(at) > 1 {
			c.note(key, "panel_rooms", Values{"n": len(at), "room": at[0].room}, fmt.Sprintf("the PDUs on it are in %d rooms; it is put in %s, where most of them are", len(at), at[0].room))
		}
		return at[0], true
	}
	if drawnIn {
		var only []string
		for _, r := range c.doc.Rooms {
			if r.Site == site {
				only = append(only, r.Name)
			}
		}
		if len(only) == 1 {
			return odRoom{site, only[0]}, true
		}
	}
	return odRoom{}, false
}

// powerCircuits makes a circuit of each breaker a carried PDU is on, with the PDUs on it.
func (c *odConverter) powerCircuits(pdus []odDevice, placed map[int64]PowerPanel) {
	at := map[odCircuitKey]int{}
	for _, v := range pdus {
		id, key := v.DeviceID.int(), odDeviceKey(v)
		feeds := []struct {
			panel int64
			pole  string
		}{{v.PanelID.int(), v.PanelPole.s()}, {v.PanelID2.int(), v.PanelPole2.s()}}
		for i, f := range feeds {
			second := i == 1
			if f.panel <= 0 {
				continue
			}
			p, ok := placed[f.panel]
			if !ok {
				// A panel openDCIM listed and that is not carried says why itself.
				if _, listed := c.panels[f.panel]; !listed {
					c.note(key, "panel_unlisted", Values{"id": f.panel}, fmt.Sprintf("openDCIM has it on panel id %d, which it did not list; it is on no circuit here", f.panel))
				}
				continue
			}
			if f.pole == "" {
				c.note(key, "panel_no_pole", Values{"panel": p.Name}, fmt.Sprintf("openDCIM has it on panel %s with no pole; it is on no circuit here", p.Name))
				continue
			}
			panel := c.panels[f.panel]
			volts, phases, ok := breakerVolts(panel.PanelVoltage.int(), v.BreakerSize.int())
			amps := v.InputAmperage.int()
			if !ok || volts < 1 || volts > 1000 || amps < 1 || amps > 1000 {
				c.note(key, "circuit_unknown", Values{"panel": p.Name, "pole": f.pole}, fmt.Sprintf("openDCIM has it on panel %s, pole %s, without the panel's voltage, the poles of the breaker or the PDU's input current, which a circuit needs; it is on no circuit here", p.Name, f.pole))
				continue
			}
			name, breaker := breakerPoles(f.pole, v.BreakerSize.int(), panel.NumberScheme.s())
			k := odCircuitKey{f.panel, strings.ToLower(name)}
			n, ok := at[k]
			if !ok {
				n = len(c.doc.PowerCircuits)
				at[k] = n
				c.doc.PowerCircuits = append(c.doc.PowerCircuits, PowerCircuit{Site: p.Site, Room: p.Room, Panel: p.Name, Name: name, Breaker: breaker,
					Volts: volts, Amps: amps, Phases: phases})
			} else if was := c.doc.PowerCircuits[n]; was.Volts != volts || was.Amps != amps {
				c.note(key, "breaker_shared", Values{"breaker": name, "panel": p.Name, "volts": was.Volts, "amps": was.Amps}, fmt.Sprintf("it shares breaker %s of panel %s with another PDU of another voltage or current; the circuit has the first one's, %d V and %d A", name, p.Name, was.Volts, was.Amps))
			}
			if second {
				c.note(key, "second_feed", Values{"breaker": name, "panel": p.Name}, fmt.Sprintf("openDCIM has its second feed on breaker %s of panel %s; that circuit comes over without it, as dcimsum puts a PDU on one circuit", name, p.Name))
				continue
			}
			c.doc.PowerCircuits[n].PDUs = append(c.doc.PowerCircuits[n].PDUs, c.devName[id])
		}
	}
}

// breakerVolts is the voltage and the phases of a breaker of so many poles on a panel of a voltage,
// as openDCIM works out what a PDU on it can draw: three poles are three phases at the panel's
// voltage, two one phase between two of its lines, one a line and neutral, the panel's voltage over
// the square root of 3. Another number of poles says nothing of the phases.
func breakerVolts(panelVolts, poles int64) (volts, phases int64, ok bool) {
	switch poles {
	case 3:
		return panelVolts, 3, true
	case 2:
		return panelVolts, 1, true
	case 1:
		return int64(math.Round(float64(panelVolts) / math.Sqrt(3))), 1, true
	}
	return 0, 0, false
}

// breakerPoles names a breaker as openDCIM does, its first pole and the others its size spans joined
// by dashes, and writes its poles as dcimsum keeps them, 1,3,5. A busway's breaker, one of one pole
// or one whose pole is no number is its pole as it is. Poles too long for dcimsum's 30 letters are
// left out of the breaker, as the name has them.
func breakerPoles(pole string, size int64, scheme string) (name, breaker string) {
	name, breaker = pole, pole
	if first, err := strconv.ParseInt(pole, 10, 64); err == nil && scheme != "Busway" && size > 1 {
		step := int64(1)
		if scheme == "Odd/Even" {
			step = 2
		}
		poles := make([]string, 0, size)
		for i := int64(0); i < size; i++ {
			poles = append(poles, strconv.FormatInt(first+i*step, 10))
		}
		name, breaker = strings.Join(poles, "-"), strings.Join(poles, ",")
	}
	if len(breaker) > 30 {
		breaker = ""
	}
	return name, breaker
}
