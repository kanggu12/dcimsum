package plandraw

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
)

// A rack as it is drawn: laid on its back with its foot at its front edge, as on the page
// (RackTop.tsx). Its name is on a plate along the front, and behind it stand its devices, each
// where it is, in the colours the racks are painted in.

// The greys inside a cabinet: the empty bay, the lines of its units, and what a plate is written
// with when it is lit.
const (
	bayDark = "#0e0e0e"
	unit    = "#2b2c2f"
	plain   = "#424549"
	onLight = "#15171a"
	track   = "#2c2d2f"
)

// The widths of letters on a plate, as shares of their size.
const monoWide = 0.62

// slat is one device in its rack: how high it stands and how far across, as shares of the bay, and
// its colour. One seen from the other side of the rack is behind.
type slat struct {
	lo, hi, x, w float64
	colour       string
	behind       bool
}

// tintOf is the colour of one device by what the racks are painted by. most is the most watts a
// device of the room draws for each of its units, or the most kilograms it has for each.
func tintOf(paint string, d *model.Device, roles []model.DeviceRole, most float64, heat Heat) string {
	o := &d.Observed
	switch paint {
	case "health":
		switch {
		case d.Status == "failed" || d.Health == "critical":
			return badDot
		case d.Health == "warning":
			return warnDot
		case d.Health == "ok":
			return fine
		}
	case "role":
		if d.RoleID != nil {
			return roleColour(roles, *d.RoleID)
		}
	case "team":
		if d.Team != nil {
			return roleColour(roles, d.Team.ID)
		}
	case "power":
		if o.PowerState != "off" && o.PowerWatts != nil {
			share := *o.PowerWatts / float64(max(1, d.HeightU)) / math.Max(1, most)
			return mix(wattLow, wattHigh, math.Max(0, math.Min(1, share)))
		}
	case "weight":
		if d.WeightKG != nil && most > 0 {
			return mix(massLow, massHigh, math.Min(1, *d.WeightKG/float64(max(1, d.HeightU))/most))
		}
	case "temp":
		if o.InletC != nil && !o.PowerStale {
			return airTint(*o.InletC, heat)
		}
	case "drift":
		switch {
		case d.DriftCount > 0:
			return warnDot
		case o.LastSSHAt != nil || o.LastBMCAt != nil:
			return fine
		}
	case "cluster":
		switch state := model.NodeStateOf(d.Nodes); state {
		case "":
			// What is no node is dimmer than any of them, as the paint says nothing of it.
			return bareTint
		case model.NodeUnknown:
		default:
			return nodeLights[state].Mark
		}
	case "fill":
		return roomTint
	default:
		if m := lights[d.Status].Mark; m != "" {
			return m
		}
	}
	return offDot
}

// densest is the most watts a device of these draws for each unit it takes, or the most kilograms
// it has for each when racks are painted by weight.
func densest(paint string, devices []model.Device) float64 {
	most := 0.0
	for i := range devices {
		d := &devices[i]
		v := d.WeightKG
		if paint != "weight" {
			v = d.Observed.PowerWatts
		}
		if v != nil && d.HeightU > 0 {
			most = math.Max(most, *v/float64(d.HeightU))
		}
	}
	return most
}

// slatsOf is what is seen of the devices on the front of each rack.
func slatsOf(in Plan) map[int64][]slat {
	high := make(map[int64]float64, len(in.Racks))
	for i := range in.Racks {
		high[in.Racks[i].ID] = float64(in.Racks[i].HeightU)
	}
	most := densest(in.Paint, in.Devices)
	out := map[int64][]slat{}
	// What devices of others take, which whoever the picture is for does not see, is not drawn as free.
	for i := range in.Racks {
		r := &in.Racks[i]
		for _, t := range r.Taken {
			if behind := t.Face == "rear"; !behind || t.FullDepth {
				units, bays := float64(max(1, r.HeightU)), max(1, t.Bays)
				out[r.ID] = append(out[r.ID], slat{float64(t.PositionU-1) / units, math.Min(1, float64(t.PositionU-1+t.HeightU)/units), float64(max(1, t.Bay)-1) / float64(bays), 1 / float64(bays), bareTint, behind})
			}
		}
	}
	for i := range in.Devices {
		d := &in.Devices[i]
		if d.RackID == nil || d.PositionU == nil || d.HeightU < 1 || high[*d.RackID] < 1 {
			continue
		}
		behind := d.Face == "rear"
		if behind && !d.FullDepth {
			continue
		}
		units := high[*d.RackID]
		lo, hi := float64(*d.PositionU-1)/units, math.Min(1, float64(*d.PositionU-1+d.HeightU)/units)
		if lo >= 1 {
			continue
		}
		bays := max(1, d.Bays)
		out[*d.RackID] = append(out[*d.RackID], slat{lo, hi, float64(max(1, d.Bay)-1) / float64(bays), 1 / float64(bays), tintOf(in.Paint, d, in.Roles, most, in.Heat), behind})
	}
	return out
}

// band is units of a rack that are reserved, as shares of its height. behind is on its rear alone.
type band struct {
	lo, hi float64
	behind bool
}

// keptOf is what is reserved in each rack.
func keptOf(in Plan) map[int64][]band {
	high := make(map[int64]int64, len(in.Racks))
	for i := range in.Racks {
		high[in.Racks[i].ID] = in.Racks[i].HeightU
	}
	out := map[int64][]band{}
	for i := range in.Kept {
		v := &in.Kept[i]
		units := high[v.RackID]
		if units < 1 || v.PositionU > units {
			continue
		}
		out[v.RackID] = append(out[v.RackID], band{float64(v.PositionU-1) / float64(units), math.Min(1, float64(v.PositionU-1+v.HeightU)/float64(units)), !v.FullDepth && v.Face == "rear"})
	}
	return out
}

// shape is a rack laid out in its own frame, its front edge at the bottom: how high the plate with
// its name is, where its devices stand, and how large its words are.
type shape struct {
	plate      float64
	bay        box
	size       float64
	note       string
	small      float64
	under      bool
	roomForBay bool
}

// shapeOf lays a rack out in its box. sideways is for one turned a quarter, whose plate is as wide
// as its name is long.
func shapeOf(b box, r *model.Rack, l look, sideways bool) shape {
	long := width(r.Name, 1) / 0.58 * monoWide
	out := shape{plate: math.Max(2.5, math.Min(5, b.d*0.12))}
	noteLong := width(l.Note, 1) / 0.58 * monoWide
	if sideways {
		// The name lies across the depth of the rack, half of it at the most.
		out.size = math.Min(11, math.Min((b.d*0.5-6)/math.Max(1, long), b.w*0.5))
		if l.Note != "" && b.w >= 26 && out.size > 0 {
			out.note, out.under = l.Note, true
			out.small = math.Min(out.size*0.95, (b.d*0.5-6)/math.Max(1, noteLong))
		}
		if out.size > 0 {
			out.plate = math.Max(long*out.size, noteLong*out.small) + 8
		}
	} else {
		out.size = math.Min(11, math.Min((b.w-5)/math.Max(1, long), b.d*0.3))
		out.plate = math.Max(out.plate, out.size*1.5)
		switch {
		case l.Note == "":
		case long*out.size+noteLong*11+14 <= b.w:
			out.note, out.small = l.Note, math.Min(11, out.size)
		case b.d >= 60:
			out.note, out.under, out.small = l.Note, true, math.Min(out.size*0.95, (b.w-5)/math.Max(1, noteLong))
			out.plate = out.size*1.4 + out.small*1.3
		}
	}
	edge := math.Max(1.5, math.Min(5, b.w*0.06))
	out.bay = box{b.x + edge, b.y + edge, b.w - 2*edge, b.d - out.plate - edge - 1}
	out.roomForBay = b.w >= 10 && out.bay.d >= 12
	return out
}

// shadow is what a rack keeps the light off: a step to the lower right of all of them alike.
func (p *page) shadow(r *model.Rack, l look) {
	if l.Dashed {
		return
	}
	b := foot(r.XMM, r.YMM, r.WidthMM, r.DepthMM, r.Rotation)
	p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="#000000" fill-opacity=".16"/>`+"\n", n(p.x(b.x)+2), n(p.y(b.y)+3), n(b.w*p.s), n(b.d*p.s))
}

// air is the floor in front of a rack in the colour of the air it takes in, fainter in three steps.
func (p *page) air(r *model.Rack, l look) {
	if l.Tint == "" {
		return
	}
	b := p.turned(r.XMM, r.YMM, r.WidthMM, r.DepthMM, r.Rotation)
	deep := 300 * p.s
	for i, a := range []string{".46", ".27", ".12"} {
		p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" fill-opacity="%s"/>`, n(b.x), n(b.y+b.d+deep*float64(i)), n(b.w), n(deep), l.Tint, a)
	}
	p.f("</g>\n")
}

// rack draws a cabinet with its devices: the bay, the slats in it, its level at the side of them,
// and the plate along its front, filled with the colour of trouble or with its light as a line.
func (p *page) rack(r *model.Rack, l look, slats []slat, kept []band, paint string) {
	b := p.turned(r.XMM, r.YMM, r.WidthMM, r.DepthMM, r.Rotation)
	defer p.f("</g>\n")
	s := shapeOf(b, r, l, r.Rotation%180 != 0)
	front := b.y + b.d
	if l.Dashed {
		// Not there yet: its outline alone.
		p.rect(b.in(0.5), ink3, ink3, ` fill-opacity=".07" stroke-dasharray="4 3"`)
		p.f(`<path d="M%s %sh%s" stroke="%s" stroke-dasharray="4 3"/>`, n(b.x+1), n(front-s.plate), n(b.w-2), ink3)
		return
	}
	p.rect(b.in(0.5), cabinet, frame, "")
	if s.roomForBay {
		bay := s.bay
		p.rect(bay, bayDark, "none", "")
		units := float64(max(1, r.HeightU))
		u := bay.d / units
		if u >= 3 {
			var d strings.Builder
			for i := 1.0; i < units; i++ {
				fmt.Fprintf(&d, "M%s %sh%s", n(bay.x), n(bay.y+u*i), n(bay.w))
			}
			p.f(`<path d="%s" stroke="%s" stroke-width=".6"/>`, d.String(), unit)
		}
		// The level of its power or its weight, beside what it is of. Of the temperature the devices
		// and the floor are the level.
		if l.Gauge > 0 && (paint == "power" || paint == "weight") {
			thick := math.Max(2.5, math.Min(14, bay.w*0.14))
			base := l.Gauge
			if !l.Plain {
				base = math.Min(base, full)
			}
			p.rect(box{bay.x, bay.y, thick, bay.d}, track, "none", "")
			p.rect(box{bay.x, bay.y + bay.d*(1-base), thick, bay.d * base}, l.Tint, "none", "")
			if l.Gauge > base {
				p.rect(box{bay.x, bay.y + bay.d*(1-l.Gauge), thick, bay.d * (l.Gauge - base)}, warnDot, "none", "")
			}
			bay.x, bay.w = bay.x+thick+1.5, bay.w-thick-1.5
		}
		// Under the devices: one that somebody put there all the same covers it.
		for _, k := range kept {
			faint := ""
			if k.behind {
				faint = ` fill-opacity=".45"`
			}
			p.rect(box{bay.x, bay.y + bay.d*(1-k.hi), bay.w, bay.d * (k.hi - k.lo)}, "url(#kept)", "none", faint)
		}
		p.slats(slats, bay, u)
	}
	if l.Ring && l.Mark != "" {
		p.rect(box{b.x + 1, front - s.plate, b.w - 2, s.plate - 1}, l.Mark, "none", "")
		return
	}
	colour := plain
	if l.Mark != "" {
		colour = l.Mark
	}
	p.front(l, b.x+1, front-1.75, b.w-2, 2.5, colour)
}

// slats draws the devices of a rack, those of one colour as one shape: a hall has thousands.
func (p *page) slats(list []slat, bay box, u float64) {
	gap := math.Max(0.3, u*0.22)
	if u >= 5 {
		gap = 1
	}
	type ink struct {
		colour string
		behind bool
	}
	paths := map[ink]*strings.Builder{}
	var order []ink
	for _, s := range list {
		k := ink{s.colour, s.behind}
		d := paths[k]
		if d == nil {
			d = &strings.Builder{}
			paths[k] = d
			order = append(order, k)
		}
		side := 0.0
		if s.w < 1 {
			side = 0.4
		}
		wide := bay.w*s.w - 2*side
		fmt.Fprintf(d, "M%s %sh%sv%sh%sz", n(bay.x+bay.w*s.x+side), n(bay.y+bay.d*(1-s.hi)+gap/2), n(wide), n(math.Max(0.5, bay.d*(s.hi-s.lo)-gap)), n(-wide))
	}
	// What is behind first, so that a device on the front lies over it.
	slices.SortStableFunc(order, func(a, b ink) int {
		switch {
		case a.behind == b.behind:
			return 0
		case a.behind:
			return -1
		}
		return 1
	})
	for _, k := range order {
		faint := ""
		if k.behind {
			faint = ` fill-opacity=".42"`
		}
		p.f(`<path d="%s" fill="%s"%s/>`, paths[k], k.colour, faint)
	}
}

// rackName writes a rack's name on its plate, upright whichever way the rack faces, with its
// number beside it or under it. A picture can be looked at as near as one likes, so a name too
// small for a screen is still there.
func (p *page) rackName(r *model.Rack, l look) {
	b := box{p.x(float64(r.XMM)), p.y(float64(r.YMM)), float64(r.WidthMM) * p.s, float64(r.DepthMM) * p.s}
	s := shapeOf(b, r, l, r.Rotation%180 != 0)
	if s.size < 1 {
		return
	}
	cx, cy := b.x+b.w/2, b.y+b.d/2
	// From the middle of the rack to the middle of the plate, the way its front faces.
	off := b.d/2 - s.plate/2
	switch r.Rotation {
	case 90:
		cx -= off
	case 180:
		cy -= off
	case 270:
		cx += off
	default:
		cy += off
	}
	lit := l.Ring && l.Mark != "" && !l.Dashed
	colour, weight, second := onDark, ` font-weight="500"`, onDark2
	switch {
	case l.Dashed:
		colour, second = ink2, ink3
	case lit:
		colour, weight, second = onLight, bold, onLight
	}
	font := ` font-family='` + mono + `'` + weight
	here := p.boxOf(r)
	ground := cabinet
	if lit {
		ground = l.Mark
	}
	if slices.ContainsFunc(p.trays, here.over) && !l.Dashed {
		// Under a tray the name is written over its rungs on a plate of its own.
		long := math.Max(width(r.Name, s.size*1.07), width(s.note, s.small*1.07)) + 4
		high := s.size * 1.3
		if s.under {
			high += s.small * 1.2
		} else if s.note != "" {
			long = b.w - 4
		}
		p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s"/>`, n(cx-long/2), n(cy-high/2), n(long), n(high), ground)
	}
	switch {
	case s.note == "":
		p.text(cx, cy+s.size*0.35, s.size, colour, "middle", font, r.Name)
	case s.under:
		p.text(cx, cy-s.small*0.5+s.size*0.28, s.size, colour, "middle", font, r.Name)
		p.text(cx, cy+s.size*0.5+s.small*0.42, s.small, second, "middle", font, s.note)
	default:
		half := b.w/2 - 5
		p.text(cx-half, cy+s.size*0.35, s.size, colour, "start", font, r.Name)
		p.text(cx+half, cy+s.size*0.35, s.small, second, "end", font, s.note)
	}
}

// boxOf is what a rack covers of the picture.
func (p *page) boxOf(r *model.Rack) box {
	b := foot(r.XMM, r.YMM, r.WidthMM, r.DepthMM, r.Rotation)
	return box{p.x(b.x), p.y(b.y), b.w * p.s, b.d * p.s}
}

// walls draws the room's walls round its floor, open where a door stands in one, and gives how
// thick they are.
func (p *page) walls(r *model.Room, objects []model.RoomObject, w, d float64) float64 {
	t := p.wall()
	p.f(`<path d="M%s %sh%sv%sh%szM%s %sh%sv%sh%sz" fill="url(#cut)" stroke="%s" fill-rule="evenodd"/>`+"\n",
		n(p.x0-t), n(p.y0-t), n(w+2*t), n(d+2*t), n(-w-2*t), n(p.x0), n(p.y0), n(w), n(d), n(-w), mass)
	near := func(v float64) bool { return math.Abs(v) < 60 }
	for i := range objects {
		o := &objects[i]
		if o.Kind != "door" {
			continue
		}
		b := foot(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation)
		var gap box
		switch {
		case o.Rotation == 0 && near(b.y+b.d-float64(r.DepthMM)):
			gap = box{p.x(b.x), p.y0 + d, b.w * p.s, t}
		case o.Rotation == 180 && near(b.y):
			gap = box{p.x(b.x), p.y0 - t, b.w * p.s, t}
		case o.Rotation == 90 && near(b.x):
			gap = box{p.x0 - t, p.y(b.y), t, b.d * p.s}
		case o.Rotation == 270 && near(b.x+b.w-float64(r.WidthMM)):
			gap = box{p.x0 + w, p.y(b.y), t, b.d * p.s}
		default:
			continue
		}
		p.opening(gap, o.Rotation%180 == 0)
	}
	return t
}

// openings opens a wall drawn inside the room where a door's front edge lies on it.
func (p *page) openings(w *model.RoomObject, objects []model.RoomObject) {
	f := foot(w.XMM, w.YMM, w.WMM, w.DMM, w.Rotation)
	level := f.w >= f.d
	for i := range objects {
		o := &objects[i]
		if o.Kind != "door" || (o.Rotation%180 == 0) != level {
			continue
		}
		b := foot(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation)
		front := map[int]float64{0: b.y + b.d, 90: b.x, 180: b.y, 270: b.x + b.w}[int(o.Rotation)]
		if level {
			from, to := math.Max(b.x, f.x), math.Min(b.x+b.w, f.x+f.w)
			if front >= f.y-60 && front <= f.y+f.d+60 && to-from >= 1 {
				p.opening(box{p.x(from), p.y(f.y), (to - from) * p.s, f.d * p.s}, true)
			}
			continue
		}
		from, to := math.Max(b.y, f.y), math.Min(b.y+b.d, f.y+f.d)
		if front >= f.x-60 && front <= f.x+f.w+60 && to-from >= 1 {
			p.opening(box{p.x(f.x), p.y(from), f.w * p.s, (to - from) * p.s}, false)
		}
	}
}

// opening is where a wall is open: the paper between its two ends, and its faces thin across it.
func (p *page) opening(b box, level bool) {
	down := fmt.Sprintf("M%s %sv%sM%s %sv%s", n(b.x), n(b.y), n(b.d), n(b.x+b.w), n(b.y), n(b.d))
	flat := fmt.Sprintf("M%s %sh%sM%s %sh%s", n(b.x), n(b.y), n(b.w), n(b.x), n(b.y+b.d), n(b.w))
	over, ends, faces := box{b.x - 1, b.y, b.w + 2, b.d}, flat, down
	if level {
		over, ends, faces = box{b.x, b.y - 1, b.w, b.d + 2}, down, flat
	}
	p.rect(over, paper, "none", "")
	p.f(`<path d="%s" fill="none" stroke="%s" stroke-width=".8"/><path d="%s" fill="none" stroke="%s"/>`+"\n", faces, dimLine, ends, mass)
}

// wall is how thick the room's walls are drawn.
func (p *page) wall() float64 { return math.Max(4, math.Min(12, 130*p.s)) }
