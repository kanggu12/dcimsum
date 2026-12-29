package plandraw

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Layers are the sheets of a plan that can be left out, as the page can put them out of sight.
var Layers = []string{"racks", "walls", "units", "trays", "words", "dims", "picture"}

// layerOf is the sheet a thing on the floor is on.
func layerOf(kind string) string {
	switch kind {
	case "wall", "column", "door", "ramp":
		return "walls"
	case "tray":
		return "trays"
	case "zone", "label", "arrow":
		return "words"
	}
	return "units"
}

// Plan is what a picture is made of.
type Plan struct {
	Room    *model.Room
	Racks   []model.Rack
	Objects []model.RoomObject
	Devices []model.Device
	// Roles are what the devices are for, and in a plan painted by team the teams: each has its colour and its name.
	Roles []model.DeviceRole
	// Kept are the units of the racks that are reserved.
	Kept []model.RackReservation
	// Picture is the file of the picture under the plan; none when the room has none.
	Picture []byte
	// Paint is one of Paints, Lang one of Langs, and Hide the sheets left out.
	Paint string
	Lang  string
	Hide  []string
	// Heat is where an inlet temperature is a warning and critical.
	Heat Heat
	// At is when it was drawn, as it is written under the room's name.
	At time.Time
}

// The greys of a light sheet of paper and of a cabinet on it.
const (
	paper   = "#ffffff"
	ink     = "#15171a"
	ink2    = "#3b3f44"
	ink3    = "#4e5359"
	line    = "#e1e3e7"
	edge    = "#b5b9bf"
	block   = "#eff0f3"
	mass    = "#3b4045"
	hatch   = "#8c9198"
	dimLine = "#7d8289"
	cabinet = "#212223"
	frame   = "#3d4043"
	onDark  = "#edeff0"
	onDark2 = "#c3c8cc"
)

const (
	sans = `Pretendard, "Noto Sans KR", "Malgun Gothic", system-ui, sans-serif`
	mono = `"JetBrains Mono", Consolas, Menlo, ui-monospace, monospace`
)

// The room round the floor: the tiles' names stand in it at the top and the left, and at the foot and
// the right the lengths, which take more. sheet is where the frame of the drawing runs, pad where words
// begin within it, and title how high the block at its foot is.
const (
	margin = 62
	sheet  = 16
	pad    = 34
	title  = 58
)

// page is the picture as it is written.
type page struct {
	bytes.Buffer
	// s is how many pixels a millimetre is, and x0, y0 where the floor's corner is.
	s, x0, y0 float64
	w         words
	// racks is where the racks stand, for what is written over them to keep off their names.
	racks []box
	// trays is where the cable trays hang, whose rungs a rack's name keeps clear of; floor is the
	// room.
	trays []box
	floor box
}

// f writes a piece of it.
func (p *page) f(format string, args ...any) { fmt.Fprintf(p, format, args...) }

func (p *page) x(mm float64) float64 { return p.x0 + mm*p.s }
func (p *page) y(mm float64) float64 { return p.y0 + mm*p.s }

// n is a length in the picture, to a hundredth of a pixel.
func n(v float64) string { return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) }

// esc is text as it may stand in XML. Signs XML cannot hold are replaced.
func esc(s string) string {
	var b strings.Builder
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// width is about how wide text is in letters of a size: a Korean or Chinese letter is nearly as
// wide as it is high, and a Latin one a little more than half.
func width(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		if unicode.In(r, unicode.Hangul, unicode.Han, unicode.Hiragana, unicode.Katakana) || r >= 0xff00 && r < 0xff61 {
			w += 1.0
		} else {
			w += 0.58
		}
	}
	return w * size
}

// text writes words at a point; attrs is what else the element has.
func (p *page) text(x, y, size float64, colour, anchor, attrs, s string) {
	p.f(`<text x="%s" y="%s" font-size="%s" fill="%s" text-anchor="%s"%s>%s</text>`+"\n", n(x), n(y), n(size), colour, anchor, attrs, esc(s))
}

// bold and halo are attributes of words: heavy ones, and ones with an edge of the ground's colour
// round them, where they stand over lines.
const bold = ` font-weight="700"`

func halo(ground string) string {
	return ` paint-order="stroke" stroke="` + ground + `" stroke-width="3" stroke-linejoin="round"`
}

// Draw is the plan as an SVG picture.
func Draw(in Plan) []byte {
	r := in.Room
	w, ok := langs[in.Lang]
	if !ok {
		w = langs["en"]
	}
	// A rack 600 mm wide is 60 pixels, in which its name can be read. A small room is drawn
	// larger, and a floor of hundreds of metres smaller.
	hidden := func(layer string) bool { return slices.Contains(in.Hide, layer) }
	long := float64(max(r.WidthMM, r.DepthMM))
	s := math.Min(math.Max(0.1, math.Min(0.16, 1000/long)), 6000/long)
	p := &page{s: s, w: w}
	floorW, floorD := float64(r.WidthMM)*s, float64(r.DepthMM)*s
	right, under := float64(margin), p.wall()+30
	if !hidden("dims") {
		right, under = sheet+18+dimRoom+p.wall(), p.wall()+dimRoom+34
	}
	total := math.Max(780, margin+floorW+right)
	// A narrow room stands in the middle of what its name and legend take.
	p.x0, p.y0 = margin+(total-margin-right-floorW)/2, sheet+22+p.wall()+18

	racks := in.Racks
	if hidden("racks") {
		racks = nil
	}
	of := statsOf(in.Devices)
	// What the PDUs of a rack measure is its power, as on the plan itself.
	for _, r := range in.Racks {
		if s := of[r.ID]; s != nil && r.PDUPowerW != nil {
			s.watts = r.PDUPowerW
		}
	}
	sc := scaleOf(in.Paint, racks, of)
	looks := make(map[int64]look, len(racks))
	for i := range racks {
		looks[racks[i].ID] = lookOf(in.Paint, &racks[i], of[racks[i].ID], in.Roles, sc, in.Heat)
	}

	// What stands on the floor, the lowest first: areas, tiles, the rest, racks, and what hangs
	// over them.
	type thing struct {
		level int
		shape func()
		name  func()
	}
	var things []thing
	walls := 0
	p.floor = box{p.x0, p.y0, floorW, floorD}
	for i := range in.Objects {
		o := &in.Objects[i]
		if hidden(layerOf(o.Kind)) {
			continue
		}
		level := 2
		switch o.Kind {
		case "zone":
			level = 0
		case "tile":
			level = 1
		case "tray", "sensor":
			level = 4
		}
		if o.Kind == "tray" {
			b := foot(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation)
			p.trays = append(p.trays, box{p.x(b.x), p.y(b.y), b.w * s, b.d * s})
		}
		if o.Kind == "wall" {
			// Under the doors in it, and open where they are.
			things = slices.Insert(things, walls, thing{level, func() { p.object(o); p.openings(o, in.Objects) }, func() { p.objectName(o) }})
			walls++
			continue
		}
		things = append(things, thing{level, func() { p.object(o) }, func() { p.objectName(o) }})
	}
	slats, kept := slatsOf(in), keptOf(in)
	if len(kept) > 0 && len(racks) > 0 {
		p.f(`<pattern id="kept" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="1.8" height="5" fill="%s" fill-opacity=".7"/></pattern>`+"\n", roomTint)
	}
	for i := range racks {
		k := &racks[i]
		p.racks = append(p.racks, p.boxOf(k))
		things = append(things, thing{3, func() { p.rack(k, looks[k.ID], slats[k.ID], kept[k.ID], in.Paint) }, func() { p.rackName(k, looks[k.ID]) }})
	}
	slices.SortStableFunc(things, func(a, b thing) int { return a.level - b.level })

	// The walls, the floor between them, and on it everything.
	var body bytes.Buffer
	var doors []model.RoomObject
	if !hidden("walls") {
		doors = in.Objects
	}
	p.f(`<pattern id="cut" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><path d="M0 0v5" stroke="%s" stroke-width="2.2"/></pattern>`+"\n", hatch)
	p.walls(r, doors, floorW, floorD)
	p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s"/>`+"\n", n(p.x0), n(p.y0), n(floorW), n(floorD), paper)
	if pic := r.Picture; pic != nil && len(in.Picture) > 0 && !hidden("picture") {
		// Cut at the walls by a drawing of its own.
		p.f(`<svg x="%s" y="%s" width="%s" height="%s"><image x="%s" y="%s" width="%s" height="%s" opacity="%s" preserveAspectRatio="none" href="data:%s;base64,`,
			n(p.x0), n(p.y0), n(floorW), n(floorD), n(float64(pic.XMM)*s), n(float64(pic.YMM)*s), n(float64(pic.WidthMM)*s),
			n(float64(pic.WidthMM)*s*float64(pic.HPx)/float64(pic.WPx)), n(float64(pic.Opacity)/100), pic.Type)
		enc := base64.NewEncoder(base64.StdEncoding, p)
		enc.Write(in.Picture)
		enc.Close()
		p.f(`"/></svg>` + "\n")
	}
	p.tiles(r, floorW, floorD)
	if in.Paint == "temp" {
		for i := range racks {
			p.air(&racks[i], looks[racks[i].ID])
		}
	}
	for i := range racks {
		p.shadow(&racks[i], looks[racks[i].ID])
	}
	for _, t := range things {
		t.shape()
	}
	for _, t := range things {
		t.name()
	}
	if !hidden("dims") {
		at := make([]box, len(racks))
		for i := range racks {
			at[i] = foot(racks[i].XMM, racks[i].YMM, racks[i].WidthMM, racks[i].DepthMM, racks[i].Rotation)
		}
		var cooling []box
		for i := range in.Objects {
			if o := &in.Objects[i]; o.Kind == "cooling" && !hidden("units") {
				cooling = append(cooling, foot(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation))
			}
		}
		p.dims(withInRow(at, cooling), float64(r.WidthMM), float64(r.DepthMM))
	}
	y := p.y0 + floorD + under
	if !hidden("racks") {
		y = p.legend(in, legend(in.Paint, looks, in.Devices, in.Roles, w, in.Heat), notes(in.Paint, looks, sc, w, in.Heat), total, y) + 24
	}
	y = p.block(in, total, y)
	body.Write(p.Bytes())
	p.Reset()

	p.f(`<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family='%s'>`+"\n", n(total), n(y), n(total), n(y), sans)
	p.f("<title>%s</title>\n", esc(r.Name))
	p.f(`<rect width="%s" height="%s" fill="%s"/>`+"\n", n(total), n(y), paper)
	p.Write(body.Bytes())
	p.f("</svg>\n")
	return p.Bytes()
}

// fit is text cut to a width, with dots for what is left out.
func fit(s string, size, room float64) string {
	if width(s, size) <= room {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && width(string(r)+"...", size) > room {
		r = r[:len(r)-1]
	}
	return string(r) + "..."
}

func metres(mm int64) string { return strconv.FormatFloat(float64(mm)/1000, 'f', -1, 64) }

// every is the smallest of 1, 2, 5, 10 ... steps that stand at least least pixels apart.
func every(step, least float64) int {
	for _, k := range []int{1, 2, 5, 10, 20, 50, 100, 200, 500} {
		if float64(k)*step >= least {
			return k
		}
	}
	return 1000
}

// tiles draws the floor's tiles and their names: letters across, numbers down.
func (p *page) tiles(r *model.Room, w, d float64) {
	tile := float64(max(1, r.TileMM))
	step := tile * p.s
	// Where four tiles meet, a small cross: lines all over the floor ran through what is on it.
	k := float64(every(step, math.Max(14, math.Max(w, d)/120))) * step
	var path strings.Builder
	for x := k; x < w-0.5; x += k {
		for y := k; y < d-0.5; y += k {
			fmt.Fprintf(&path, "M%s %sh6m-3 -3v6", n(p.x0+x-3), n(p.y0+y))
		}
	}
	if path.Len() > 0 {
		p.f(`<path d="%s" fill="none" stroke="%s"/>`+"\n", path.String(), edge)
	}
	t := p.wall()
	// A stroke at each joint of the tiles beside the walls, between their names, as on a ruler.
	var marks strings.Builder
	for v, by := 0.0, float64(every(step, 6))*step; v < w+by; v += by {
		fmt.Fprintf(&marks, "M%s %sv-4", n(p.x0+math.Min(v, w)), n(p.y0-t))
	}
	for v, by := 0.0, float64(every(step, 6))*step; v < d+by; v += by {
		fmt.Fprintf(&marks, "M%s %sh-4", n(p.x0-t), n(p.y0+math.Min(v, d)))
	}
	p.f(`<path d="%s" fill="none" stroke="%s" stroke-width=".8"/>`+"\n", marks.String(), dimLine)
	cols, rows := int(math.Ceil(w/step-1e-6)), int(math.Ceil(d/step-1e-6))
	least := 16.0
	if cols > 26 {
		least = 24
	}
	font := ` font-family='` + mono + `'`
	for i := 0; i < cols; i += every(step, least) {
		p.text(p.x0+(float64(i)*step+math.Min(float64(i+1)*step, w))/2, p.y0-t-7, 11, ink3, "middle", font, TileName(i))
	}
	for i := 0; i < rows; i += every(step, 16) {
		p.text(p.x0-t-6, p.y0+(float64(i)*step+math.Min(float64(i+1)*step, d))/2+3.5, 11, ink3, "end", font, strconv.Itoa(i+1))
	}
}

// TileName is the letters of a column of tiles, from 0: A to Z, then AA.
func TileName(i int) string {
	out := ""
	for n := i + 1; n > 0; n = (n - 1) / 26 {
		out = string(rune('A'+(n-1)%26)) + out
	}
	return out
}

// box is what a thing covers on the floor once it is turned about its middle.
type box struct{ x, y, w, d float64 }

func foot(x, y, w, d, rotation int64) box {
	b := box{float64(x), float64(y), float64(w), float64(d)}
	if rotation == 90 || rotation == 270 {
		return box{b.x + (b.w-b.d)/2, b.y + (b.d-b.w)/2, b.d, b.w}
	}
	return b
}

// turned opens a group with a thing turned about its middle, and gives its box as it stands
// before the turn, in pixels.
func (p *page) turned(x, y, w, d, rotation int64) box {
	b := box{p.x(float64(x)), p.y(float64(y)), float64(w) * p.s, float64(d) * p.s}
	if rotation != 0 {
		p.f(`<g transform="rotate(%d %s %s)">`, rotation, n(b.x+b.w/2), n(b.y+b.d/2))
	} else {
		p.f("<g>")
	}
	return b
}

// rect is a box with a fill and an edge; attrs is what else it has.
func (p *page) rect(b box, fill, stroke, attrs string) {
	p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s"%s/>`, n(b.x), n(b.y), n(math.Max(0, b.w)), n(math.Max(0, b.d)), fill, stroke, attrs)
}

// in is a box made smaller on every side.
func (b box) in(by float64) box { return box{b.x + by, b.y + by, b.w - 2*by, b.d - 2*by} }

// front draws the light along the front of a rack, or of its swatch in the legend.
func (p *page) front(l look, x, y, long, thick float64, colour string) {
	dashes := ""
	if l.Dashes {
		dashes = ` stroke-dasharray="4 3"`
	}
	p.f(`<path d="M%s %sh%s" stroke="%s" stroke-width="%s"%s/>`, n(x), n(y), n(long), colour, n(thick), dashes)
	if l.Half {
		p.f(`<path d="M%s %sh%s" stroke="%s" stroke-width="%s"/>`, n(x+long/2), n(y), n(long/2), offDot, n(thick))
	}
}

// object draws one thing on the floor that is not a rack, each kind by its silhouette.
func (p *page) object(o *model.RoomObject) {
	b := p.turned(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation)
	defer p.f("</g>\n")
	// lines draws a path in the colour of an edge.
	lines := func(d, colour string) {
		if d != "" {
			p.f(`<path d="%s" fill="none" stroke="%s"/>`, d, colour)
		}
	}
	switch o.Kind {
	case "zone":
		p.rect(b, ink3, ink3, ` fill-opacity=".07" stroke-dasharray="6 4"`)
	case "wall":
		// Hatched between its faces, as what a plan cuts through is.
		p.rect(b, "url(#cut)", mass, "")
	case "column":
		p.rect(b, ink3, ink3, "")
		lines(fmt.Sprintf("M%s %sl%s %sM%s %sl%s %s", n(b.x), n(b.y), n(b.w), n(b.d), n(b.x+b.w), n(b.y), n(-b.w), n(b.d)), paper)
	case "tray":
		// A ladder: two rails and its rungs, with what is under it in sight.
		p.rect(b, ink3, ink3, ` fill-opacity=".1"`)
		gap := math.Max(6, 300*p.s)
		var d strings.Builder
		if b.w >= b.d {
			for v := gap; v < b.w-1; v += gap {
				fmt.Fprintf(&d, "M%s %sv%s", n(b.x+v), n(b.y), n(b.d))
			}
		} else {
			for v := gap; v < b.d-1; v += gap {
				fmt.Fprintf(&d, "M%s %sh%s", n(b.x), n(b.y+v), n(b.w))
			}
		}
		lines(d.String(), "#8b9097")
	case "tile":
		p.rect(b, block, ink3, "")
		// Rows of holes, as many as can be told apart, up to eight a side.
		holes := func(px float64) int { return int(math.Max(0, math.Min(8, math.Floor((px-4)/5)))) }
		nx, ny := holes(b.w), holes(b.d)
		for i := 1; i <= nx; i++ {
			for j := 1; j <= ny; j++ {
				p.f(`<circle cx="%s" cy="%s" r="1" fill="%s"/>`, n(b.x+b.w*float64(i)/float64(nx+1)), n(b.y+b.d*float64(j)/float64(ny+1)), ink3)
			}
		}
	case "cooling":
		p.rect(b, block, ink3, "")
		// Its fans along the longer side, as one looks down on it.
		long := b.d >= b.w
		far, near := math.Max(b.w, b.d), math.Min(b.w, b.d)
		ats, r := fans(far, near, p.nameAlong(o, b))
		for _, at := range ats {
			x, y := b.x+at, b.y+b.d/2
			if long {
				x, y = b.x+b.w/2, b.y+at
			}
			p.f(`<circle cx="%s" cy="%s" r="%s" fill="none" stroke="%s"/><circle cx="%s" cy="%s" r="%s" fill="%s"/>`, n(x), n(y), n(r), ink3, n(x), n(y), n(r*0.24), ink3)
			for a := 0; a < 360; a += 72 {
				p.f(`<path d="M%s %sq%s %s %s %s" transform="rotate(%d %s %s)" fill="none" stroke="%s" stroke-width=".9"/>`, n(x), n(y-r*0.24), n(r*0.5), n(-r*0.2), n(r*0.28), n(-r*0.64), a, n(x), n(y), ink3)
			}
		}
	case "ups":
		p.rect(b, block, ink3, "")
		// Its modules side by side, and its name under them.
		k := math.Max(2, math.Min(8, math.Round(b.w/(b.d*0.42))))
		low := 0.0
		if o.Rotation == 0 && b.d >= 44 {
			low = 18
		}
		if wide := (b.w - 10 - 3*(k-1)) / k; wide > 3 && b.d-low > 16 {
			for i := 0.0; i < k; i++ {
				p.rect(box{b.x + 5 + i*(wide+3), b.y + 5, wide, b.d - low - 10}, paper, edge, "")
			}
		}
	case "panel":
		p.rect(b, block, ink3, "")
		p.f(`<path d="M%s %sV%sH%sZ" fill="%s" fill-opacity=".45"/>`, n(b.x), n(b.y+b.d), n(b.y), n(b.x+b.w), ink3)
	case "fan":
		p.rect(b, block, ink3, "")
		r, x, y := math.Min(b.w, b.d)/2-2, b.x+b.w/2, b.y+b.d/2
		if r > 3 {
			p.f(`<circle cx="%s" cy="%s" r="%s" fill="none" stroke="%s"/>`, n(x), n(y), n(r), ink3)
			for a := range 4 {
				p.f(`<path d="M%s %sq%s %s %s %sz" transform="rotate(%d %s %s)" fill="%s" stroke="%s" stroke-width=".8"/>`, n(x), n(y), n(r*0.55), n(-r*0.75), n(r*0.9), n(-r*0.1), a*90, n(x), n(y), edge, ink3)
			}
		}
	case "sensor":
		r, x, y := math.Max(3, math.Min(b.w, b.d)/2-1), b.x+b.w/2, b.y+b.d/2
		p.f(`<circle cx="%s" cy="%s" r="%s" fill="%s" stroke="%s"/><circle cx="%s" cy="%s" r="%s" fill="%s"/>`, n(x), n(y), n(r), paper, ink3, n(x), n(y), n(math.Max(1.5, r*0.4)), ink2)
	case "ramp":
		p.rect(b, block, ink3, "")
		// Lines across it, closer together towards its top.
		k := math.Min(9, math.Floor(b.d/6))
		var d strings.Builder
		for i := 1.0; i <= k; i++ {
			fmt.Fprintf(&d, "M%s %sh%s", n(b.x+1), n(b.y+b.d*math.Pow(i/(k+1), 1.5)), n(b.w-2))
		}
		lines(d.String(), edge)
	case "arrow":
		half := b.d / 2
		head, shaft, y := math.Min(b.w/2, half*1.6), math.Max(0.75, half*0.35), b.y+half
		p.f(`<path d="M%s %sH%sV%sL%s %sL%s %sV%sH%sZ" fill="%s"/>`, n(b.x), n(y-shaft), n(b.x+b.w-head), n(b.y), n(b.x+b.w), n(y), n(b.x+b.w-head), n(b.y+b.d), n(y+shaft), n(b.x), ink3)
	case "door":
		// The leaf standing open at its hinge, as thick as one is, the arc it sweeps and the sill.
		r, y := math.Min(b.w, b.d), b.y+b.d
		p.f(`<path d="M%s %sA%s %s 0 0 1 %s %sH%s" fill="none" stroke="%s" stroke-width=".8"/>`, n(b.x), n(y-r), n(r), n(r), n(b.x+r), n(y), n(b.x), dimLine)
		p.rect(box{b.x, y - r, p.leaf(), r}, "none", mass, "")
	case "label":
		// Words alone.
	default:
		p.rect(b, block, ink3, "")
	}
}

// The sizes of the words on the floor and of the name in the corner of an area, as on the page.
var (
	wordPx = map[string]float64{"small": 11, "normal": 13, "large": 18, "huge": 26}
	zonePx = map[string]float64{"small": 11, "normal": 12, "large": 16, "huge": 22}
)

// leaf is how thick the leaf of a door is drawn: 45 mm, and never less than its two lines need.
func (p *page) leaf() float64 { return math.Max(2.5, 45*p.s) }

// objectName writes what a thing is called. Walls, columns and doors are plain by their shape;
// the rest say what they are when nobody has named them.
func (p *page) objectName(o *model.RoomObject) {
	s := p.nameOf(o)
	if s == "" {
		return
	}
	f := foot(o.XMM, o.YMM, o.WMM, o.DMM, o.Rotation)
	b := box{p.x(f.x), p.y(f.y), f.w * p.s, f.d * p.s}
	cx, cy := b.x+b.w/2, b.y+b.d/2
	switch o.Kind {
	case "label":
		size := wordPx[o.TextSize]
		if size == 0 {
			size = wordPx["normal"]
		}
		p.text(cx, cy+size*0.34, size, ink2, "middle", bold, s)
	case "zone":
		size := zonePx[o.TextSize]
		if size == 0 {
			size = zonePx["normal"]
		}
		p.text(b.x+6, b.y+4+size*0.87, size, ink3, "start", "", s)
	case "sensor":
		long := width(s, 11)
		at := besideOf(b, long, 13, p.racks, p.floor)
		p.text(at.x+long/2, at.y+11, 11, ink2, "middle", halo(paper), s)
	case "door":
		// On the floor its leaf swings over, as far from the leaf as from the arc (doorWord of web/src/lib/floor.ts).
		w, d := float64(o.WMM)*p.s, float64(o.DMM)*p.s
		r, beside, under := math.Min(w, d), p.leaf(), 0.0
		if o.Rotation%180 != 0 {
			beside, under = under, beside
		}
		v := math.Max(r*0.3, under+8)
		end := math.Sqrt(math.Max(0, r*r-(v+4.5)*(v+4.5)))
		sin, cos := math.Sincos(float64(o.Rotation) * math.Pi / 180)
		hx, hy := -w/2*cos-d/2*sin, -w/2*sin+d/2*cos
		dx, dy := math.Copysign(1, cos+sin), math.Copysign(1, sin-cos)
		p.text(cx+hx+dx*(beside+end)/2, cy+hy+dy*v+4, 11, ink2, "middle", halo(paper), fit(s, 11, end-beside-5))
	case "fan", "arrow":
		p.text(cx, b.y+b.d+12, 11, ink2, "middle", halo(paper), s)
	default:
		colour, ground := ink2, block
		switch o.Kind {
		case "wall", "column":
			colour, ground = paper, ink3
		case "tray":
			ground = paper
		}
		// Along the longer side, and as large as it goes in.
		along, across, turn := b.w, b.d, ""
		if b.d > b.w && width(s, 11) > b.w-6 {
			along, across = b.d, b.w
			turn = fmt.Sprintf(` transform="rotate(-90 %s %s)"`, n(cx), n(cy))
		}
		size := math.Min(12, math.Min(11*(along-6)/math.Max(1, width(s, 11)), across*0.8))
		if o.Kind == "tray" {
			off, ok := clearAlong(b, width(s, size), size, p.racks, p.floor)
			if !ok {
				return
			}
			if b.w >= b.d {
				cx += off
			} else {
				cy += off
			}
			if turn != "" {
				turn = fmt.Sprintf(` transform="rotate(-90 %s %s)"`, n(cx), n(cy))
			}
		}
		if o.Kind == "ups" && o.Rotation == 0 && b.d >= 44 {
			cy = b.y + b.d - 11
		}
		if size >= 1 {
			switch o.Kind {
			case "cooling", "tray", "ramp", "tile", "ups":
				// Over louvres, rungs or holes the name lies on a plate of the thing's own ground: an
				// edge round the letters left the lines in sight between them.
				long := math.Min(width(s, size)+8, math.Max(b.w, b.d)-2)
				p.f(`<rect x="%s" y="%s" width="%s" height="%s" fill="%s"%s/>`, n(cx-long/2), n(cy-size*0.72), n(long), n(size*1.44), ground, turn)
			}
			p.text(cx, cy+size*0.34, size, colour, "middle", halo(ground)+turn, s)
		}
	}
}

// fans is where the fans of a cooling unit are along its longer side, and how large: spread over
// all of it, or, where its name stands in the middle and takes long of it, over what is free at
// both ends. Fans under the name were cut through by it. As the page has them (fansOf).
func fans(far, near, long float64) ([]float64, float64) {
	free, most := far, 6.0
	if long > 0 {
		free, most = (far-long)/2, 3
	}
	k := math.Max(1, math.Min(most, math.Round(free/(near*0.95))))
	r := math.Min(near*0.36, free/k*0.42)
	if r <= 4 {
		return nil, 0
	}
	var at []float64
	for i := 0.0; i < k; i++ {
		v := free * (i + 0.5) / k
		at = append(at, v)
		if long > 0 {
			at = append(at, far-v)
		}
	}
	return at, r
}

// nameAlong is how much of the longer side of a unit its name takes: its length where it runs the
// same way, and else the height of its plate.
func (p *page) nameAlong(o *model.RoomObject, b box) float64 {
	s := p.nameOf(o)
	if s == "" {
		return 0
	}
	along, across, same := b.w, b.d, b.w > b.d
	if b.d > b.w && width(s, 11) > b.w-6 {
		along, across, same = b.d, b.w, true
	}
	size := math.Min(12, math.Min(11*(along-6)/math.Max(1, width(s, 11)), across*0.8))
	if same {
		return width(s, size) + 10
	}
	return size*1.44 + 4
}

// nameOf is what is written on a thing: its name, or else what it is.
func (p *page) nameOf(o *model.RoomObject) string {
	if o.Label != "" {
		return o.Label
	}
	return p.w["plan.obj."+o.Kind]
}

// clearAlong is how far from the middle of a run the words on it go, long and high as they are: in
// the middle, or else at the end of it that is clear of the racks, or just past an end, still on
// the floor, as on the page. Where there is no such place it is false: the racks' names count for
// more.
func clearAlong(run box, long, high float64, racks []box, floor box) (float64, bool) {
	across := run.w >= run.d
	half := math.Max(run.w, run.d) / 2
	end, past := half-long/2-8, half+long/2+8
	places := []float64{0, past, -past}
	if end > 0 {
		places = []float64{0, end, -end, past, -past}
	}
	for _, off := range places {
		at := box{run.x + run.w/2 - high/2, run.y + run.d/2 + off - long/2, high, long}
		if across {
			at = box{run.x + run.w/2 + off - long/2, run.y + run.d/2 - high/2, long, high}
		}
		inside := at.x >= floor.x && at.y >= floor.y && at.x+at.w <= floor.x+floor.w && at.y+at.d <= floor.y+floor.d
		if inside && !slices.ContainsFunc(racks, at.over) {
			return off, true
		}
	}
	return 0, false
}

// besideOf is where the words of a small thing go: to its right, or else to the side of it, under it or over it, where there
// is no rack, or the least of any. As the page has them (lib/floor.ts).
func besideOf(of box, long, high float64, racks []box, floor box) box {
	cx, cy := of.x+of.w/2, of.y+of.d/2
	sides := []box{{of.x + of.w + 4, cy - high/2, long, high}, {of.x - 4 - long, cy - high/2, long, high}, {cx - long/2, of.y + of.d + 2, long, high}, {cx - long/2, of.y - 2 - high, long, high}}
	best, least := sides[0], math.Inf(1)
	for _, at := range sides {
		if at.x < floor.x || at.y < floor.y || at.x+at.w > floor.x+floor.w || at.y+at.d > floor.y+floor.d {
			continue
		}
		covered := 0.0
		for _, r := range racks {
			covered += max(0, min(at.x+at.w, r.x+r.w)-max(at.x, r.x)) * max(0, min(at.y+at.d, r.y+r.d)-max(at.y, r.y))
		}
		if covered < least {
			best, least = at, covered
		}
	}
	return best
}

// over tells whether two boxes cover any of the same ground.
func (b box) over(r box) bool {
	return b.x < r.x+r.w && r.x < b.x+b.w && b.y < r.y+r.d && r.y < b.y+b.d
}

// legend writes what the racks are painted by and how many there are of each, in lines as wide as
// the picture, and gives where the last of them stands.
func (p *page) legend(in Plan, rows []row, notes []string, total, y float64) float64 {
	x := float64(pad)
	// put gives the place of the next words, on another line when they do not go on this one.
	put := func(w float64) float64 {
		if x > pad && x+w > total-pad {
			x, y = pad, y+22
		}
		at := x
		x += w + 22
		return at
	}
	title := p.w["plan.paint.by."+in.Paint]
	p.text(put(width(title, 12)), y, 12, ink, "start", bold, title)
	for _, r := range rows {
		words := fit(r.words, 12, total-2*pad-60)
		count := strconv.Itoa(r.count)
		if r.devices > 0 {
			// Of one, English has it without the last letter.
			if count = p.w.of("plan.legend.devices", "n", r.devices); r.devices == 1 {
				count = strings.TrimSuffix(count, "s")
			}
		}
		at := put(22 + width(words, 12) + 6 + width(count, 12))
		dash := ""
		if r.Dashed {
			dash = ` stroke-dasharray="3 2"`
		}
		// A rack of those it counts, small: its bay, and its plate or its light.
		b := box{at, y - 13, 12, 17}
		if r.Dashed {
			p.rect(b, "none", ink3, dash)
		} else {
			p.rect(b, cabinet, frame, "")
			bay := box{b.x + 1.5, b.y + 1.5, b.w - 3, b.d - 7.5}
			p.rect(bay, bayDark, "none", "")
			if r.Gauge > 0 {
				p.rect(box{bay.x, bay.y + bay.d*(1-r.Gauge), bay.w, bay.d * r.Gauge}, r.Tint, "none", "")
			}
			switch {
			case r.Ring && r.Mark != "":
				p.rect(box{b.x + 0.5, b.y + b.d - 5, b.w - 1, 4.5}, r.Mark, "none", "")
			case r.Mark != "":
				p.front(r.look, b.x+0.5, b.y+b.d-1.75, b.w-1, 2.5, r.Mark)
			}
		}
		p.f("\n")
		p.f(`<text x="%s" y="%s" font-size="12" fill="%s">%s <tspan fill="%s">%s</tspan></text>`+"\n", n(at+19), n(y), ink2, esc(words), ink3, count)
	}
	// The units that are reserved, hatched as in the racks, and how many there are.
	var units int64
	for i := range in.Kept {
		units += in.Kept[i].HeightU
	}
	if units > 0 {
		words, count := p.w["rack.legend.reserved"], strconv.FormatInt(units, 10)+" U"
		at := put(22 + width(words, 12) + 6 + width(count, 12))
		b := box{at, y - 13, 12, 17}
		p.rect(b, bayDark, roomTint, "")
		p.rect(b, "url(#kept)", "none", "")
		p.f(`<text x="%s" y="%s" font-size="12" fill="%s">%s <tspan fill="%s">%s</tspan></text>`+"\n", n(at+19), n(y), ink2, esc(words), ink3, count)
	}
	for _, s := range notes {
		p.text(put(width(s, 12)), y, 12, ink3, "start", "", s)
	}
	return y
}

// block draws the frame of the drawing and the block at its foot that says what it is of: the room and
// its site, how large it is, a bar of a round length, so that it can be measured on paper at whatever
// size it is printed, and when it was drawn. It gives where the picture ends.
func (p *page) block(in Plan, total, y float64) float64 {
	r := in.Room
	end, right := y+title, total-sheet
	p.f(`<path d="M%d %dH%sV%sH%dz" fill="none" stroke="%s" stroke-width="1.5"/>`, sheet, sheet, n(right), n(end), sheet, ink)
	// From the right: the date, the bar, the size; the name has the rest, in smaller letters if it is long.
	long, says := p.scaleBar(total / 8)
	date := right - 120
	bar := date - 36 - long - 8 - width(says, 12)
	size := p.w.of("plan.room.size_tiles", "w", metres(r.WidthMM), "d", metres(r.DepthMM), "tile", r.TileMM)
	from := bar - 36 - width(size, 12)
	p.f(`<path d="M%d %sH%sM%s %sV%sM%s %sV%sM%s %sV%s" fill="none" stroke="%s"/>`+"\n", sheet, n(y), n(right), n(from), n(y), n(end), n(bar), n(y), n(end), n(date), n(y), n(end), ink)
	letters := 18.0
	if width(r.Name, letters) > from-pad-14 {
		letters = 13
	}
	p.text(pad, y+27, letters, ink, "start", bold, fit(r.Name, letters, from-pad-14))
	p.text(pad, y+45, 12, ink2, "start", "", fit(r.SiteName, 12, from-pad-14))
	p.text(from+18, y+25, 12, ink, "start", "", size)
	if !slices.Contains(in.Hide, "dims") {
		p.text(from+18, y+45, 12, ink2, "start", "", p.w["plan.layers.dims"])
	}
	p.f(`<path d="M%s %sv5h%sv-5" fill="none" stroke="%s"/>`+"\n", n(bar+18), n(y+28), n(long), ink2)
	p.text(bar+18+long+8, y+34, 12, ink, "start", "", says)
	p.text(date+18, y+25, 12, ink, "start", "", in.At.Format("2006-01-02"))
	p.text(date+18, y+45, 12, ink2, "start", "", in.At.Format("15:04"))
	return end + sheet
}

// scaleBar is how long the bar of the scale is and what it says: the longest round length that has room,
// which is more on a large sheet, as that is looked at from further away.
func (p *page) scaleBar(room float64) (float64, string) {
	mm := 500.0
	for _, v := range []float64{1000, 2000, 5000, 10000, 20000, 50000, 100000} {
		if v*p.s <= math.Max(120, room) {
			mm = v
		}
	}
	if mm < 1000 {
		return mm * p.s, "500 mm"
	}
	return mm * p.s, metres(int64(mm)) + " m"
}

// unsafeName is what is left out of a file name.
var unsafeName = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// FileName is a room's name as a file's: its letters and digits, with underscores for the rest.
func FileName(room string) string {
	s := strings.Trim(unsafeName.ReplaceAllString(room, "_"), "_")
	if s == "" {
		return "room"
	}
	return strings.ToLower(s)
}
