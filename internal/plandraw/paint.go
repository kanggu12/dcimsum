// Package plandraw draws the plan of a room as an SVG picture, to keep, print or put in a
// document: the floor with its racks and what else stands on it, their names, and the legend of
// what the racks are painted by.
//
// The page draws its own plan (web/src/pages/plan), to be pressed and dragged. What a rack is
// painted by and the words of the legend are the same in both, and the tests hold them together:
// the page's own tests read the same cases (testdata/paint.json), and the words are looked up in
// the page's.
package plandraw

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Paints are the ways to paint racks, the first when none is asked for.
var Paints = []string{"health", "status", "role", "team", "power", "weight", "temp", "drift", "fill", "cluster"}

// The inlet temperature a level starts at, and the share past which a level is nearly full. See
// paint.ts for where they come from.
const (
	coldest = 15
	full    = 0.9
)

// Heat is the inlet temperatures from which a rack is warm and hot: the limits of the settings,
// from which they are a warning and critical.
type Heat struct{ Warm, Hot float64 }

// top is the temperature at which a level is full: where it is critical, and 10 degrees over the
// coldest where that is set very low.
func (h Heat) top() float64 { return math.Max(h.Hot, coldest+10) }

// degrees writes a temperature whole, or, where rounding would carry it over a limit it is not
// over, with the digit that says so, rounded down. As the page does it (paint.ts).
func degrees(v float64, heat Heat) string {
	whole := math.Floor(v + 0.5)
	if (v >= heat.Warm) != (whole >= heat.Warm) || (v >= heat.Hot) != (whole >= heat.Hot) {
		return strconv.FormatFloat(math.Floor(v*10)/10, 'f', 1, 64)
	}
	return strconv.Itoa(int(whole))
}

// The colours of a rack's light, its level and what is past 90 % of it: those of a cabinet on the
// page, written out, as a picture has no style sheet of its own.
const (
	fine    = "#3f90b9"
	warnDot = "#f0c543"
	badDot  = "#ff5251"
	tealDot = "#42a3fd"
	offDot  = "#7a7a7a"
	unsaid  = "#a3a3a3"
	// A node that was set aside, and a device that is a node of no cluster.
	asideDot = "#c4c4c4"
	bareTint = "#424242"
	// The levels, by what they are of: units, power, weight, and air from cold to mild.
	roomTint = "#589cf6"
	wattTint = "#f0dda9"
	wattLow  = "#3f3a2f"
	wattHigh = "#feeab2"
	massTint = "#c3c9cd"
	massLow  = "#3a3e41"
	massHigh = "#d5dadd"
	coldTint = "#24648b"
	mildTint = "#eae8dd"
)

// spare are the colours of roles without one of their own, in the order of the roles.
var spare = []string{"#32a0c5", "#b69d3a", "#2d74ca", "#df7789", "#518133"}

// stats is what the devices of a rack say together.
type stats struct {
	devices, failed, drift, on, off int
	// Devices read at least once: only those can be as recorded.
	read int
	// Devices with a critical issue open or out of order, with a warning and nothing worse, and of
	// the rest in service those that are well and those nothing is known of.
	critical, warning, ok, unknown int
	worst                          string
	watts                          *float64
	inlet                          *float64
	role                           int64
	// What the devices whose weight is recorded weigh together, and how many others there are.
	kg        *float64
	unweighed int
	// nodes are the devices that a cluster has as a node, by the state it says they are in.
	nodes map[string]int
}

// statsOf reads the devices of a room, by rack.
func statsOf(devices []model.Device) map[int64]*stats {
	out := map[int64]*stats{}
	units := map[int64]map[int64]int64{}
	// The roles in the order their first device comes, which decides between two alike.
	order := map[int64][]int64{}
	for i := range devices {
		d := &devices[i]
		if d.RackID == nil {
			continue
		}
		s := out[*d.RackID]
		if s == nil {
			s = &stats{}
			out[*d.RackID] = s
		}
		s.devices++
		if s.worst == "" || rank(d.Status) < rank(s.worst) {
			s.worst = d.Status
		}
		if d.Status == "failed" {
			s.failed++
		}
		switch {
		case d.Status == "failed" || d.Health == "critical":
			s.critical++
		case d.Health == "warning":
			s.warning++
		case d.Health == "ok":
			s.ok++
		case d.Status == "active":
			s.unknown++
		}
		if d.DriftCount > 0 {
			s.drift++
		}
		if state := model.NodeStateOf(d.Nodes); state != "" {
			if s.nodes == nil {
				s.nodes = map[string]int{}
			}
			s.nodes[state]++
		}
		if d.Observed.LastSSHAt != nil || d.Observed.LastBMCAt != nil {
			s.read++
		}
		switch d.Observed.PowerState {
		case "on":
			s.on++
		case "off":
			s.off++
		}
		// What a BMC said before it stopped answering is not what is drawn now.
		if w := d.Observed.PowerWatts; w != nil {
			sum := *w
			if s.watts != nil {
				sum += *s.watts
			}
			s.watts = &sum
		}
		if c := d.Observed.InletC; c != nil && !d.Observed.PowerStale && (s.inlet == nil || *c > *s.inlet) {
			s.inlet = c
		}
		if d.WeightKG == nil {
			s.unweighed++
		} else {
			sum := *d.WeightKG
			if s.kg != nil {
				sum = model.Kilos(sum + *s.kg)
			}
			s.kg = &sum
		}
		if d.RoleID != nil {
			if units[*d.RackID] == nil {
				units[*d.RackID] = map[int64]int64{}
			}
			if _, ok := units[*d.RackID][*d.RoleID]; !ok {
				order[*d.RackID] = append(order[*d.RackID], *d.RoleID)
			}
			units[*d.RackID][*d.RoleID] += max(1, d.HeightU)
		}
	}
	for rack, roles := range order {
		var most int64
		for _, r := range roles {
			if n := units[rack][r]; n > most {
				most, out[rack].role = n, r
			}
		}
	}
	return out
}

func rank(status string) int { return slices.Index(model.WorstFirst, status) }

// look is how a rack is drawn: the light along its front and whether its outline takes the colour
// (trouble), a dashed outline (a plan), the line of the legend it counts under, the number under
// its name and whether that is trouble, and how high its level stands; plain is a level whose end
// means nothing.
type look struct {
	Mark string `json:"-"`
	// Half is a light in two halves, some on and some off, and Dashes one of devices that nothing
	// is known of.
	Half   bool    `json:"half"`
	Dashes bool    `json:"dashes"`
	Ring   bool    `json:"ring"`
	Dashed bool    `json:"dashed"`
	Key    string  `json:"key"`
	Note   string  `json:"note"`
	Tone   string  `json:"tone"`
	Gauge  float64 `json:"gauge"`
	// Tint is the colour of the level; the page has it as a name of its style sheet.
	Tint  string `json:"-"`
	Plain bool   `json:"plain"`
}

// lights are the lights of the statuses; a plan has none.
var lights = map[string]look{
	"failed":          {Mark: badDot, Ring: true},
	"decommissioning": {Mark: warnDot, Ring: true},
	"offline":         {Mark: offDot, Ring: true},
	"staged":          {Mark: tealDot},
	"planned":         {Dashed: true},
	"active":          {Mark: fine},
}

// conditions are the lights of how the devices of a rack are doing together.
var conditions = map[string]look{
	"critical": {Mark: badDot, Ring: true, Tone: "bad"},
	"warning":  {Mark: warnDot, Ring: true, Tone: "warn"},
	"ok":       {Mark: fine},
	"unknown":  {Mark: unsaid, Dashes: true},
	"idle":     {Mark: offDot},
	"planned":  {Dashed: true},
}

// nodeLights are the lights of what the clusters say of their nodes. One that was set aside is no
// fault: its light is a plain white, and no outline takes it.
var nodeLights = map[string]look{
	model.NodeDown:    {Mark: badDot, Ring: true, Tone: "bad"},
	model.NodeFiring:  {Mark: warnDot, Ring: true, Tone: "warn"},
	model.NodeDrained: {Mark: asideDot},
	model.NodeUnknown: {Mark: unsaid, Dashes: true},
	model.NodeReady:   {Mark: fine},
}

// rackHealth is how the devices of a rack are doing together: the worst of them. A rack out of
// order is critical itself; one in which nothing is in service says that and not "unknown", as
// nobody expects to hear from it.
func rackHealth(own string, s *stats) string {
	switch {
	case own == "failed" || s != nil && s.critical > 0:
		return "critical"
	case s == nil && own == "active":
		return "empty"
	case s == nil && own == "planned":
		return "planned"
	case s == nil:
		return "idle"
	case s.warning > 0:
		return "warning"
	case s.ok > 0:
		return "ok"
	case s.unknown > 0:
		return "unknown"
	case s.worst == "planned":
		return "planned"
	}
	return "idle"
}

// scale is what the level of a rack's power or weight is of: its own limit when every rack with a
// value has one, or else the most that a rack of the room has.
type scale struct {
	own  bool
	most float64
}

// limited is what a paint with a level measures of a rack, and the rack's own limit of it.
func limited(paint string, r *model.Rack, s *stats) (value, limit *float64) {
	if paint == "weight" {
		return s.kg, r.MaxWeightKG
	}
	if r.PowerBudgetW != nil {
		w := float64(*r.PowerBudgetW)
		limit = &w
	}
	return s.watts, limit
}

func scaleOf(paint string, racks []model.Rack, of map[int64]*stats) *scale {
	out := scale{own: true, most: 1}
	read := 0
	for i := range racks {
		s := of[racks[i].ID]
		if s == nil {
			continue
		}
		value, limit := limited(paint, &racks[i], s)
		if value == nil {
			continue
		}
		read++
		out.own = out.own && limit != nil
		out.most = max(out.most, *value)
	}
	if read == 0 {
		return nil
	}
	return &out
}

// rackState is the status a rack shows: the worst of its devices, or its own where that is trouble
// and worse.
func rackState(own string, s *stats) string {
	if s == nil || rank(own) <= rank("offline") && rank(own) < rank(s.worst) {
		return own
	}
	return s.worst
}

// lookOf is how one rack is drawn when racks are painted by paint. A planned one with nothing to be
// painted by is the dashed outline of a plan whatever that is.
func lookOf(paint string, r *model.Rack, s *stats, roles []model.DeviceRole, sc *scale, heat Heat) look {
	l := byPaint(paint, r, s, roles, sc, heat)
	bare := l.Key == "empty" || l.Key == "unknown" || l.Key == "none"
	if bare && paint != "health" && rackState(r.Status, s) == "planned" {
		return look{Key: "planned", Dashed: true, Note: l.Note}
	}
	return l
}

func byPaint(paint string, r *model.Rack, s *stats, roles []model.DeviceRole, sc *scale, heat Heat) look {
	light := func(l look, key, note, tone string) look {
		l.Key, l.Note, l.Tone = key, note, tone
		return l
	}
	switch paint {
	case "health":
		l := conditions[rackHealth(r.Status, s)]
		l.Key = rackHealth(r.Status, s)
		if s != nil && s.critical+s.warning > 0 {
			l.Note = strconv.Itoa(s.critical + s.warning)
		}
		return l
	case "role":
		switch {
		case s == nil:
			return look{Key: "empty"}
		case s.role == 0:
			return look{Mark: unsaid, Dashes: true, Key: "none"}
		}
		return look{Mark: roleColour(roles, s.role), Key: fmt.Sprintf("role-%d", s.role)}
	case "team":
		// The rack's own, also of one with nothing in it.
		if r.Team == nil {
			return look{Mark: unsaid, Dashes: true, Key: "none"}
		}
		l := look{Mark: roleColour(roles, r.Team.ID), Key: fmt.Sprintf("team-%d", r.Team.ID)}
		if len(roles) > len(spare) {
			l.Note = r.Team.Mark
		}
		return l
	case "power", "weight":
		if s == nil {
			return look{Key: "empty"}
		}
		var l look
		note := ""
		value, limit := limited(paint, r, s)
		if value != nil {
			of := sc.most
			if sc.own {
				of = *limit
			}
			l.Gauge, l.Plain = math.Min(1, *value/of), !sc.own
			if note, l.Tint = kilowatts(*value), wattTint; paint == "weight" {
				note, l.Tint = kilograms(*value), massTint
			}
		}
		if value != nil && limit != nil && *value > *limit {
			l.Mark, l.Ring = badDot, true
			return light(l, "over", note, "bad")
		}
		if paint == "weight" {
			switch {
			case value == nil:
				l.Mark, l.Dashes = unsaid, true
				return light(l, "unknown", note, "")
			case s.unweighed > 0:
				l.Mark, l.Half = fine, true
				return light(l, "some", note, "")
			}
			l.Mark = fine
			return light(l, "weighed", note, "")
		}
		switch {
		case s.on == 0 && s.off == 0:
			l.Mark, l.Dashes = unsaid, true
			return light(l, "unknown", note, "")
		case s.off == 0:
			l.Mark = fine
			return light(l, "on", note, "")
		case s.on == 0:
			l.Mark, l.Ring = offDot, true
			return light(l, "off", note, "")
		}
		l.Mark, l.Half = fine, true
		return light(l, "some", note, "")
	case "temp":
		switch {
		case s == nil:
			return look{Key: "empty"}
		case s.inlet == nil:
			return look{Mark: unsaid, Dashes: true, Key: "unknown"}
		}
		l := look{Gauge: math.Min(1, math.Max(0.04, (*s.inlet-coldest)/(heat.top()-coldest))), Tint: airTint(*s.inlet, heat), Plain: true}
		note := degrees(*s.inlet, heat) + " °C"
		switch {
		case *s.inlet >= heat.Hot:
			l.Mark, l.Ring = badDot, true
			return light(l, "hot", note, "bad")
		case *s.inlet >= heat.Warm:
			l.Mark, l.Ring = warnDot, true
			return light(l, "warm", note, "warn")
		}
		l.Mark = fine
		return light(l, "ok", note, "")
	case "drift":
		switch {
		case s == nil:
			return look{Key: "empty"}
		case s.drift > 0:
			return look{Mark: warnDot, Ring: true, Key: "drift", Note: strconv.Itoa(s.drift), Tone: "warn"}
		}
		if s.read == 0 {
			return look{Mark: unsaid, Dashes: true, Key: "unknown"}
		}
		return look{Mark: fine, Key: "same"}
	case "cluster":
		// The worst state a node of the rack is in, and how many are in it where that is one to look at.
		for _, state := range model.NodeStates {
			n := 0
			if s != nil {
				n = s.nodes[state]
			}
			if n == 0 {
				continue
			}
			l := nodeLights[state]
			l.Key = state
			if state != model.NodeReady && state != model.NodeUnknown {
				l.Note = strconv.Itoa(n)
			}
			return l
		}
		return look{Key: "none"}
	case "fill":
		share := 0.0
		if r.HeightU > 0 {
			share = math.Min(1, float64(r.UsedU)/float64(r.HeightU))
		}
		l := look{Key: "part", Gauge: share, Tint: roomTint, Note: fmt.Sprintf("%d%%", int(math.Floor(share*100+0.5)))}
		if r.UsedU == 0 {
			l.Key = "empty"
		} else if share >= full {
			l.Key = "full"
		}
		if share >= full {
			l.Tone = "warn"
		}
		return l
	}
	// The status: the worst of the devices, or the rack's own where that is trouble and worse.
	if s == nil && r.Status == "active" {
		return look{Key: "empty"}
	}
	status := rackState(r.Status, s)
	note := ""
	if s != nil && s.failed > 0 {
		note = strconv.Itoa(s.failed)
	}
	return light(lights[status], status, note, "bad")
}

func roleColour(roles []model.DeviceRole, id int64) string {
	i := slices.IndexFunc(roles, func(r model.DeviceRole) bool { return r.ID == id })
	if i >= 0 && roles[i].Color != "" {
		return roles[i].Color
	}
	return spare[max(0, i)%len(spare)]
}

// TeamKinds are the teams with the colour of each, as the page has them (teamKinds in paint.ts): a team keeps its colour
// while others are added, as it goes by the order they were made in. With more teams than colours two have the same, and
// the short name of each is written on its racks.
func TeamKinds(teams []model.Team) []model.DeviceRole {
	order := make([]int64, len(teams))
	for i := range teams {
		order[i] = teams[i].ID
	}
	slices.Sort(order)
	slot, taken := map[int64]int{}, map[int]bool{}
	for _, id := range order {
		at := int((id - 1) % int64(len(spare)))
		for taken[at] && len(taken) < len(spare) {
			at = (at + 1) % len(spare)
		}
		slot[id], taken[at] = at, true
	}
	out := make([]model.DeviceRole, len(teams))
	for i := range teams {
		out[i].ID, out[i].Name, out[i].Color = teams[i].ID, teams[i].Name, spare[slot[teams[i].ID]]
	}
	return out
}

// kilowatts is a power as it is written on a rack.
func kilowatts(w float64) string {
	kw := w / 1000
	if kw < 10 {
		return fmt.Sprintf("%.1f kW", kw)
	}
	return fmt.Sprintf("%d kW", int(math.Floor(kw+0.5)))
}

// kilograms is a weight as it is written on a rack.
func kilograms(kg float64) string {
	if kg < 10 {
		return strconv.FormatFloat(math.Floor(kg*10+0.5)/10, 'f', 1, 64) + " kg"
	}
	return fmt.Sprintf("%d kg", int(math.Floor(kg+0.5)))
}

// row is one line of the legend: a swatch like the racks it counts, its words and their number.
type row struct {
	look
	words string
	count int
	// devices is of a team without a rack in the room: how many devices it has in those of others.
	devices int
}

// legend lists what the racks are painted by in a fixed order, without the lines no rack has.
func legend(paint string, looks map[int64]look, devices []model.Device, roles []model.DeviceRole, w words, heat Heat) []row {
	counts := map[string]int{}
	for _, l := range looks {
		counts[l.Key]++
	}
	// first is a look counted under a key, whose swatch stands for all of them.
	first := map[string]look{}
	for _, l := range looks {
		first[l.Key] = look{Mark: l.Mark, Half: l.Half, Dashes: l.Dashes, Ring: l.Ring, Dashed: l.Dashed}
	}
	var out []row
	add := func(key, words string, level float64) {
		if n := counts[key]; n > 0 {
			l := first[key]
			l.Key, l.Gauge, l.Tint = key, level, roomTint
			out = append(out, row{look: l, words: words, count: n})
		}
	}
	switch paint {
	case "health":
		for _, k := range []string{"critical", "warning", "ok", "unknown"} {
			add(k, w["health."+k], 0)
		}
		add("idle", w["plan.paint.idle"], 0)
		add("planned", w["status.planned"], 0)
	case "role":
		for _, r := range roles {
			add(fmt.Sprintf("role-%d", r.ID), r.Name, 0)
		}
		add("none", w["plan.paint.no_role"], 0)
	case "team":
		theirs := map[int64]int{}
		for i := range devices {
			if d := &devices[i]; d.Team != nil && d.RackID != nil {
				theirs[d.Team.ID]++
			}
		}
		for _, r := range roles {
			key := fmt.Sprintf("team-%d", r.ID)
			add(key, r.Name, 0)
			if n := theirs[r.ID]; n > 0 && counts[key] == 0 {
				out = append(out, row{look: look{Mark: roleColour(roles, r.ID), Key: key}, words: r.Name, devices: n})
			}
		}
		add("none", w["teams.none"], 0)
	case "power":
		for _, k := range [][2]string{{"over", "over"}, {"on", "on"}, {"some", "some_off"}, {"off", "off"}, {"unknown", "no_reading"}} {
			add(k[0], w["plan.paint."+k[1]], 0)
		}
	case "weight":
		for _, k := range [][2]string{{"over", "over_weight"}, {"weighed", "weighed"}, {"some", "some_unweighed"}, {"unknown", "unweighed"}} {
			add(k[0], w["plan.paint."+k[1]], 0)
		}
	case "temp":
		add("hot", w.of("plan.paint.hot", "n", int(heat.Hot)), 0)
		add("warm", w.of("plan.paint.warm", "from", int(heat.Warm), "to", int(heat.Hot)), 0)
		add("ok", w.of("plan.paint.cool", "n", int(heat.Warm)), 0)
		add("unknown", w["plan.paint.no_reading"], 0)
	case "drift":
		add("drift", w["plan.paint.differs"], 0)
		add("same", w["plan.paint.same"], 0)
		add("unknown", w["plan.paint.no_reading"], 0)
	case "fill":
		add("full", w["plan.paint.full"], 1)
		add("part", w["plan.paint.part"], 0.5)
	case "cluster":
		for _, k := range model.NodeStates {
			add(k, w["node.state."+k], 0)
		}
	default:
		for _, s := range model.WorstFirst {
			add(s, w["status."+s], 0)
		}
	}
	if slices.Contains([]string{"role", "team", "power", "weight", "temp", "drift", "fill", "cluster"}, paint) {
		add("planned", w["status.planned"], 0)
	}
	if paint == "cluster" {
		add("none", w["plan.paint.no_node"], 0)
	}
	add("empty", w["plan.paint.empty"], 0)
	return out
}

// notes are the lines under the legend that say what a level and a number mean.
func notes(paint string, looks map[int64]look, sc *scale, w words, heat Heat) []string {
	var out []string
	level, number := false, false
	for _, l := range looks {
		level = level || l.Gauge > 0
		number = number || l.Note != ""
	}
	switch {
	case paint == "temp" && level:
		out = append(out, w.of("plan.legend.level.temp", "from", coldest, "to", int(heat.top())))
	case paint == "power" && sc != nil && sc.own:
		out = append(out, w["plan.legend.level.budget"])
	case paint == "power" && sc != nil:
		out = append(out, w.of("plan.legend.level.most", "kw", fmt.Sprintf("%.1f", sc.most/1000)))
	case paint == "weight" && sc != nil && sc.own:
		out = append(out, w["plan.legend.level.limit"])
	case paint == "weight" && sc != nil:
		out = append(out, w.of("plan.legend.level.heaviest", "kg", int(math.Floor(sc.most+0.5))))
	case (paint == "health" || paint == "status" || paint == "drift" || paint == "cluster") && number:
		out = append(out, w["plan.legend.note."+paint])
	}
	return out
}

// airTint is the colour of a temperature, as on the page (lib/hues.ts): cold far under the first
// limit, pale just before it, and past a limit the colour of what it is.
func airTint(c float64, h Heat) string {
	switch {
	case c >= h.Hot:
		return badDot
	case c >= h.Warm:
		return warnDot
	}
	share := math.Max(0, math.Min(1, (c-coldest)/math.Max(1, h.Warm-coldest)))
	return mix(coldTint, mildTint, share*share)
}

// mix is a colour between two, each written as #rrggbb.
func mix(a, b string, share float64) string {
	var out [3]int
	for i := range out {
		x, _ := strconv.ParseInt(a[1+2*i:3+2*i], 16, 32)
		y, _ := strconv.ParseInt(b[1+2*i:3+2*i], 16, 32)
		out[i] = int(math.Round(float64(x) + (float64(y)-float64(x))*share))
	}
	return fmt.Sprintf("#%02x%02x%02x", out[0], out[1], out[2])
}
