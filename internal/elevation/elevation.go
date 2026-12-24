// Package elevation draws a rack as it stands, its front and its rear, as an SVG picture to keep,
// print or put in a document. The page has its own drawing of the same rack, which is pressed and
// dragged; this one only has to read well on paper, so it is dark on white whatever the theme.
package elevation

import (
	"cmp"
	"fmt"
	"html"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Options are what to draw.
type Options struct {
	// Face is front, rear, or both.
	Face string
	// Lang is the language of the words of the drawing itself: en or ko.
	Lang string
	// NoName leaves out the rack's name and room, for a page that has them over the drawing.
	NoName bool
	// Colours are the roles' colours by their ids, for the strip on a device's edge.
	Colours map[int64]string
	// Kept are the units of the rack that are reserved.
	Kept []model.RackReservation
}

// The sizes of the drawing, in its own units (pixels at full size).
const (
	unitH   = 20.0  // a rack unit
	faceW   = 320.0 // the width of the units of a face
	scaleW  = 26.0  // the column of unit numbers
	margin  = 24.0
	headH   = 54.0 // the rack's name and place
	titleH  = 22.0 // "Front" over a face
	lineH   = 18.0 // a line of the list under the faces
	between = 32.0
	standW  = 18.0 // what stands along the rack beside its units, with the space to them
)

// words are the drawing's own words.
var words = map[string]map[string]string{
	"en": {"front": "Front", "rear": "Rear", "used": "%d of %d U used", "unitless": "In the rack without a unit", "kept": "Reserved: %s", "others": "Another team"},
	"ko": {"front": "앞면", "rear": "뒷면", "used": "%[2]dU 중 %[1]dU 사용", "unitless": "랙 유닛을 차지하지 않는 장비(0U)", "kept": "예약: %s", "others": "다른 팀"},
}

// plate is a device as drawn on a face: its units, and the part of the width it takes, as a
// fraction from the left of the drawing.
type plate struct {
	d           *model.Device
	bottom, top int64
	x, w        float64
	mounted     bool
	overlap     bool
}

// layout places the devices of a rack on one of its faces. Devices that take the same space are
// drawn side by side in it and marked, so that none hides another; the rest are where they are.
func layout(height int64, devices []model.Device, face string) []plate {
	var out []plate
	for i := range devices {
		d := &devices[i]
		p, ok := store.PlacementOf(d)
		if !ok || p.HeightU == 0 || p.PositionU > height || (!p.FullDepth && p.Face != face) {
			continue
		}
		w := 1 / float64(max(p.Bays, 1))
		x := float64(p.Bay-1) * w
		if face == "rear" {
			// Bays are counted from the left of the front: from behind, the first is on the right.
			x = 1 - x - w
		}
		out = append(out, plate{d: d, bottom: p.PositionU, top: min(p.PositionU+p.HeightU-1, height), x: x, w: w, mounted: p.Face == face})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].x != out[j].x {
			return out[i].x < out[j].x
		}
		return out[i].top > out[j].top
	})
	// Plates that meet are one group. A group takes the whole width from its first to its last,
	// so a plate of no clash that stands in that width, beside a plate of the group, joins it.
	group := make([]int, len(out))
	for i := range group {
		group[i] = i
	}
	join := func(a, b int) bool {
		if a == b {
			return false
		}
		for i := range group {
			if group[i] == a {
				group[i] = b
			}
		}
		return true
	}
	const hair = 1e-9
	meets := func(a, b plate) bool { return a.bottom <= b.top && b.bottom <= a.top }
	for i := range out {
		for j := i + 1; j < len(out); j++ {
			if meets(out[i], out[j]) && out[i].x < out[j].x+out[j].w-hair && out[j].x < out[i].x+out[i].w-hair {
				out[i].overlap, out[j].overlap = true, true
				join(group[i], group[j])
			}
		}
	}
	span := func(g int) (lo, hi float64, n int) {
		lo, hi = 1, 0
		for i, p := range out {
			if group[i] == g {
				lo, hi, n = min(lo, p.x), max(hi, p.x+p.w), n+1
			}
		}
		return lo, hi, n
	}
	for again := true; again; {
		again = false
		for i := range out {
			lo, hi, n := span(group[i])
			if n < 2 {
				continue
			}
			for j := range out {
				if group[j] != group[i] && meets(out[i], out[j]) && out[j].x < hi-hair && lo < out[j].x+out[j].w-hair && join(group[j], group[i]) {
					again = true
				}
			}
		}
	}
	// Each group in lanes: a plate goes in the first lane where nothing is beside it.
	done := map[int]bool{}
	for i := range out {
		g := group[i]
		if done[g] {
			continue
		}
		done[g] = true
		lo, hi, n := span(g)
		if n < 2 {
			continue
		}
		var lanes [][]int
		lane := map[int]int{}
		for j := range out {
			if group[j] != g {
				continue
			}
			at := 0
			for ; at < len(lanes); at++ {
				free := true
				for _, k := range lanes[at] {
					free = free && !meets(out[j], out[k])
				}
				if free {
					break
				}
			}
			if at == len(lanes) {
				lanes = append(lanes, nil)
			}
			lanes[at] = append(lanes[at], j)
			lane[j] = at
		}
		w := (hi - lo) / float64(len(lanes))
		for j, at := range lane {
			out[j].x, out[j].w = lo+float64(at)*w, w
		}
	}
	return out
}

// stand is a device that stands along the rack beside its units, a vertical power strip mostly: on
// which side of the rack's rear as one faces it, and which part of that side's height it has,
// counted from the top.
type stand struct {
	d        *model.Device
	right    bool
	part, of int
}

var (
	leftName  = regexp.MustCompile(`(?i)(^|[^a-z])(l|left)$|좌$`)
	rightName = regexp.MustCompile(`(?i)(^|[^a-z])(r|right)$|우$`)
)

// standing gives the devices of no height their places along the rack, as the page does
// (web/src/lib/rackfit.ts): on the side on record, or else the one a name says, and the others by the
// order of their names to the side with fewer, the first to the left. Both go by standing.cases.json.
func standing(devices []model.Device) []stand {
	var all []*model.Device
	for i := range devices {
		if devices[i].HeightU <= 0 {
			all = append(all, &devices[i])
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return model.NaturalLess(all[i].Name, all[j].Name) })
	var left, right, rest []*model.Device
	for _, d := range all {
		switch {
		case d.StandSide == "left":
			left = append(left, d)
		case d.StandSide == "right":
			right = append(right, d)
		case leftName.MatchString(d.Name):
			left = append(left, d)
		case rightName.MatchString(d.Name):
			right = append(right, d)
		default:
			rest = append(rest, d)
		}
	}
	for _, d := range rest {
		if len(right) < len(left) {
			right = append(right, d)
		} else {
			left = append(left, d)
		}
	}
	var out []stand
	for i, d := range left {
		out = append(out, stand{d: d, part: i, of: len(left)})
	}
	for i, d := range right {
		out = append(out, stand{d: d, right: true, part: i, of: len(right)})
	}
	return out
}

// others are the devices that whoever asks does not see, as plates that say only that the units are taken. They have no id.
func others(r *model.Rack, name string) []model.Device {
	out := make([]model.Device, len(r.Taken))
	for i, t := range r.Taken {
		at := t.PositionU
		out[i].Name, out[i].RackID, out[i].PositionU, out[i].HeightU, out[i].Face, out[i].FullDepth, out[i].Bays, out[i].Bay = name, &r.ID, &at, t.HeightU, t.Face, t.FullDepth, t.Bays, t.Bay
	}
	return out
}

// SVG draws the rack.
func SVG(r *model.Rack, devices []model.Device, o Options) []byte {
	tr := words[o.Lang]
	if tr == nil {
		tr = words["en"]
	}
	devices = append(slices.Clone(devices), others(r, tr["others"])...)
	faces := []string{"front", "rear"}
	if o.Face == "front" || o.Face == "rear" {
		faces = []string{o.Face}
	}
	var unitless []string
	for i := range devices {
		if p, ok := store.PlacementOf(&devices[i]); !ok || p.HeightU == 0 || p.PositionU > r.HeightU {
			unitless = append(unitless, devices[i].Name)
		}
	}
	sort.Slice(unitless, func(i, j int) bool { return model.NaturalLess(unitless[i], unitless[j]) })

	rackH := float64(r.HeightU) * unitH
	width := margin*2 + float64(len(faces))*(scaleW+faceW) + float64(len(faces)-1)*between
	// The list under the faces, as many names to a line as fit.
	var list []string
	for _, n := range unitless {
		if k := len(list) - 1; k >= 0 && textWidth(list[k]+", "+n, 12) <= width-margin*2 {
			list[k] += ", " + n
		} else {
			list = append(list, n)
		}
	}
	head := headH
	if o.NoName {
		head = 0
	}
	height := margin*2 + head + titleH + rackH
	if len(list) > 0 {
		height += lineH * float64(len(list)+2)
	}

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%s" height="%s" viewBox="0 0 %s %s" font-family="Pretendard, 'Apple SD Gothic Neo', 'Malgun Gothic', 'Noto Sans CJK KR', 'Segoe UI', Roboto, sans-serif">`,
		n(width), n(height), n(width), n(height))
	b.WriteString(`<rect width="100%" height="100%" fill="#ffffff"/>`)
	if len(o.Kept) > 0 {
		b.WriteString(`<pattern id="kept" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="1.6" height="7" fill="#7d9cc9"/></pattern>`)
	}
	if !o.NoName {
		text(&b, margin, margin+20, 20, "#16181b", "600", "", r.Name)
		text(&b, margin, margin+40, 12, "#5b6068", "400", "", strings.Join([]string{r.RoomName, fmt.Sprintf(tr["used"], r.UsedU, r.HeightU)}, "   "))
	}
	for i, face := range faces {
		x := margin + float64(i)*(scaleW+faceW+between)
		drawFace(&b, r, devices, face, tr, x, margin+head, o)
	}
	if len(list) > 0 {
		y := margin + head + titleH + rackH + lineH*1.5
		text(&b, margin, y, 12, "#5b6068", "400", "", tr["unitless"])
		for i, l := range list {
			text(&b, margin, y+lineH*float64(i+1), 12, "#16181b", "500", "", l)
		}
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

// drawFace draws one face with its title and unit numbers, from x and y down.
func drawFace(b *strings.Builder, r *model.Rack, devices []model.Device, face string, tr map[string]string, x, y float64, o Options) {
	text(b, x+scaleW, y+14, 12, "#16181b", "600", "", tr[face])
	x0, y0 := x+scaleW, y+titleH
	h := float64(r.HeightU) * unitH
	// From behind, what stands along the rack is beside its units, which give it the room.
	faceW := faceW
	numbers := x0 - 6
	if face == "rear" {
		stands := standing(devices)
		from, wide := x0, faceW
		for _, s := range stands {
			if !s.right {
				x0, faceW = from+standW, wide-standW
			}
		}
		for _, s := range stands {
			if s.right {
				faceW = from + wide - standW - x0
				break
			}
		}
		for i, s := range stands {
			sx := from + 1
			if s.right {
				sx = from + wide - standW + 4
			}
			sh := h / float64(s.of)
			sy := y0 + sh*float64(s.part) + 1
			// Its name is written up it, in its middle, and cut to it.
			clip := fmt.Sprintf("s-%d", i)
			fmt.Fprintf(b, `<clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`, clip, n(sx), n(sy), n(standW-5), n(sh-2))
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="#ffffff" stroke="#7b818a" stroke-width="1.5"/>`, n(sx), n(sy), n(standW-5), n(sh-2))
			cx, cy := sx+(standW-5)/2, sy+(sh-2)/2
			fmt.Fprintf(b, `<g clip-path="url(#%s)"><g transform="rotate(-90 %s %s)">`, clip, n(cx), n(cy))
			text(b, cx, cy+3.5, 10, "#16181b", "600", "middle", cut(s.d.Name, 10, sh-16))
			b.WriteString("</g></g>")
		}
	}
	// The bay, with a hairline between units, inside the frame.
	fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="#f3f4f6" stroke="#30343a" stroke-width="2"/>`, n(x0), n(y0), n(faceW), n(h))
	for u := int64(1); u <= r.HeightU; u++ {
		uy := y0 + float64(r.HeightU-u)*unitH
		if u < r.HeightU {
			fmt.Fprintf(b, `<path d="M%s %sh%s" stroke="#d9dce1" stroke-width="1"/>`, n(x0+1), n(uy), n(faceW-2))
		}
		text(b, numbers, uy+unitH/2+3.5, 10, "#5b6068", "400", "end", strconv.FormatInt(u, 10))
	}
	// What is reserved, under the devices: one that somebody put there all the same lies over it.
	for i := range o.Kept {
		v := &o.Kept[i]
		if !v.FullDepth && v.Face != face || v.PositionU > r.HeightU {
			continue
		}
		top := min(r.HeightU, v.PositionU+v.HeightU-1)
		px, pw := x0+1, faceW-2
		py, ph := y0+float64(r.HeightU-top)*unitH+1, float64(top-v.PositionU+1)*unitH-2
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="url(#kept)" stroke="#5c7fb3" stroke-width="1"/>`, n(px), n(py), n(pw), n(ph))
		// On a ground of its own, as the lines would run through its letters.
		name := cut(fmt.Sprintf(tr["kept"], v.Name), 11, pw-20)
		at := py + ph/2
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="16" fill="#f3f4f6"/>`, n(px+6), n(at-8), n(textWidth(name, 11)+8))
		text(b, px+9, at+4, 11, "#3a5580", "500", "", name)
	}
	for i, p := range layout(r.HeightU, devices, face) {
		px, pw := x0+p.x*faceW+1, p.w*faceW-2
		py, ph := y0+float64(r.HeightU-p.top)*unitH+1, float64(p.top-p.bottom+1)*unitH-2
		fill, line, ink := "#ffffff", "#7b818a", "#16181b"
		dash := ""
		if !p.mounted {
			// The far end of a device mounted on the other face.
			fill, ink, dash = "#f8f9fa", "#7b818a", ` stroke-dasharray="3 2"`
		}
		if p.d.ID == 0 {
			fill, ink = "#e7e9ed", "#5b6068"
		}
		if p.overlap {
			line = "#c62f2f"
		}
		// Each plate cuts its own words: a font that is wider than the one measured with must not
		// write over the next device.
		clip := fmt.Sprintf("c-%s-%d", face, i)
		fmt.Fprintf(b, `<clipPath id="%s"><rect x="%s" y="%s" width="%s" height="%s"/></clipPath>`, clip, n(px), n(py), n(pw), n(ph))
		fmt.Fprintf(b, `<g clip-path="url(#%s)">`, clip)
		fmt.Fprintf(b, `<rect x="%s" y="%s" width="%s" height="%s" fill="%s" stroke="%s" stroke-width="1.5"%s/>`, n(px), n(py), n(pw), n(ph), fill, line, dash)
		if p.mounted && p.d.RoleID != nil && o.Colours[*p.d.RoleID] != "" {
			fmt.Fprintf(b, `<rect x="%s" y="%s" width="3" height="%s" fill="%s"/>`, n(px+1), n(py+1), n(ph-2), html.EscapeString(o.Colours[*p.d.RoleID]))
		}
		room := pw - 16
		name := cut(p.d.Name, 11, room)
		what := ""
		if p.mounted {
			what = cmp.Or(p.d.RecordedModel, p.d.Observed.Model)
		}
		// In the middle of the plate, however many units it has: one line, or the name over the model.
		at := py + ph/2 + 4
		if what != "" {
			switch left := room - textWidth(name, 11) - 12; {
			case ph >= unitH*2-2:
				at -= 7
				text(b, px+9, at+14, 10, "#5b6068", "400", "", cut(what, 10, room))
			case left > 40:
				text(b, px+pw-8, at, 10, "#5b6068", "400", "end", cut(what, 10, left))
			}
		}
		text(b, px+9, at, 11, ink, "600", "", name)
		b.WriteString("</g>")
	}
}

// text writes a line of text with its baseline at y.
func text(b *strings.Builder, x, y, size float64, fill, weight, anchor, s string) {
	if s == "" {
		return
	}
	a := ""
	if anchor != "" {
		a = ` text-anchor="` + anchor + `"`
	}
	fmt.Fprintf(b, `<text x="%s" y="%s" font-size="%s" font-weight="%s" fill="%s"%s>%s</text>`, n(x), n(y), n(size), weight, fill, a, html.EscapeString(clean(s)))
}

// clean leaves out what XML cannot hold: control characters in a name.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0xfffe || r == 0xffff {
			return -1
		}
		return r
	}, s)
}

// textWidth is about how wide a line is: the letters of East Asian writing are as wide as they
// are high, capitals and digits about two thirds, the rest a little over half.
func textWidth(s string, size float64) float64 {
	w := 0.0
	for _, r := range s {
		switch {
		case r >= 0x1100:
			w += 0.95
		case r >= 'A' && r <= 'Z':
			w += 0.68
		case r >= '0' && r <= '9':
			w += 0.6
		case strings.ContainsRune("iljt.,:;|' ()", r):
			w += 0.32
		default:
			w += 0.57
		}
	}
	return w * size
}

// cut shortens a line that is wider than room, with an ellipsis where it ends.
func cut(s string, size, room float64) string {
	if textWidth(s, size) <= room {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && textWidth(string(r)+"…", size) > room {
		r = r[:len(r)-1]
	}
	if len(r) == 0 {
		return ""
	}
	return strings.TrimRight(string(r), " -") + "…"
}

// n writes a length without digits that say nothing.
func n(v float64) string { return strconv.FormatFloat(v, 'f', -1, 32) }
