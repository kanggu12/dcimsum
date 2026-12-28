package plandraw

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// The lengths written beside the walls, as the page has them (web/src/lib/dims.ts): the whole of a
// side, and nearer to the wall the same cut where the rows of racks begin and end, so that the aisles
// can be read off the paper.

// run is a part of a side of the room, in millimetres from its corner: full where racks stand.
type run struct {
	from, to float64
	full     bool
}

// touch is how far apart two racks may stand and still be one row, in millimetres.
const touch = 50

// withInRow is the racks of a room with the cooling units that stand in a row among them, side by side
// with one and no deeper than it: the floor such a unit takes is the row's. One at a wall is not.
func withInRow(racks, cooling []box) []box {
	row := slices.Clone(racks)
	beside := func(at, long, of, its float64) bool { return math.Max(at-of-its, of-at-long) <= touch }
	within := func(at, long, of, its float64) bool { return at >= of-touch && at+long <= of+its+touch }
	left := slices.Clone(cooling)
	// Again for as long as one joins: two units may stand next to one another.
	for {
		var now, rest []box
		for _, u := range left {
			if slices.ContainsFunc(row, func(r box) bool {
				return beside(u.x, u.w, r.x, r.w) && within(u.y, u.d, r.y, r.d) || beside(u.y, u.d, r.y, r.d) && within(u.x, u.w, r.x, r.w)
			}) {
				now = append(now, u)
			} else {
				rest = append(rest, u)
			}
		}
		if len(now) == 0 {
			return row
		}
		row, left = append(row, now...), rest
	}
}

// chainOf cuts a side of the room, long as it is, where the boxes seen from it begin and end. There is
// none where the only part is the whole side, which has a line of its own.
func chainOf(boxes []box, long float64, across bool) []run {
	// What of each box lies along the side. One that sticks out of the room is cut at its wall.
	var spans [][2]float64
	for _, b := range boxes {
		lo, hi := b.y, b.y+b.d
		if across {
			lo, hi = b.x, b.x+b.w
		}
		lo, hi = math.Max(0, math.Min(long, lo)), math.Max(0, math.Min(long, hi))
		if hi-lo >= 1 {
			spans = append(spans, [2]float64{lo, hi})
		}
	}
	slices.SortFunc(spans, func(a, b [2]float64) int {
		switch {
		case a[0] < b[0]:
			return -1
		case a[0] > b[0]:
			return 1
		}
		return 0
	})
	// Racks that touch, or stand one behind the other, are one part.
	var full [][2]float64
	for _, s := range spans {
		if k := len(full) - 1; k >= 0 && s[0] <= full[k][1]+touch {
			full[k][1] = math.Max(full[k][1], s[1])
		} else {
			full = append(full, s)
		}
	}
	var out []run
	at := 0.0
	for _, s := range full {
		// Less than a millimetre from the wall, a rack is at it.
		from := at
		if s[0]-at >= 1 {
			out = append(out, run{at, s[0], false})
			from = s[0]
		}
		out = append(out, run{from, s[1], true})
		at = s[1]
	}
	if long-at >= 1 {
		out = append(out, run{at, long, false})
	} else if len(out) > 0 {
		out[len(out)-1].to = long
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// millimetres is a length as a drawing has it: whole millimetres without the unit, with a comma at
// the thousands.
func millimetres(mm float64) string {
	s := strconv.FormatInt(int64(math.Round(mm)), 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// letter is the number of a part: its middle and its width in the picture, and the side of the line it
// stands on, "over" or "under"; none where there is no room for it at either.
type letter struct {
	run
	text     string
	at, wide float64
	side     string
}

// apart is what numbers beside one another keep between them, in pixels.
const apart = 5

// lettered places the numbers of a chain: over the line where the part is long enough, or else on its
// other side where no other number is, those of the free floor first.
func lettered(chain []run, s, wide float64) []letter {
	out := make([]letter, len(chain))
	for i, r := range chain {
		l := letter{run: r, text: millimetres(r.to - r.from), at: (r.from + r.to) / 2 * s}
		l.wide = float64(len(l.text)) * wide
		if (r.to-r.from)*s >= l.wide+apart {
			l.side = "over"
		}
		out[i] = l
	}
	var under []*letter
	end := 0.0
	if len(chain) > 0 {
		end = chain[len(chain)-1].to * s
	}
	for _, full := range []bool{false, true} {
		for i := range out {
			l := &out[i]
			if l.full != full || l.side != "" {
				continue
			}
			// Beside a wall it keeps clear of the line that the whole length ends on there.
			if room := l.wide/2 + 4; end >= 2*room {
				l.at = math.Min(math.Max(l.at, room), end-room)
			}
			if !slices.ContainsFunc(under, func(u *letter) bool { return math.Abs(u.at-l.at) < (u.wide+l.wide)/2+apart }) {
				l.side = "under"
				under = append(under, l)
			}
		}
	}
	return out
}

// readable is whether a chain says enough to be drawn: at least half of its parts have their number.
func readable(ls []letter) bool {
	n := 0
	for _, l := range ls {
		if l.side != "" {
			n++
		}
	}
	return len(ls) > 0 && n*2 >= len(ls)
}

// How far from the wall the two lines run, and how much all of it takes past the wall, in pixels.
const (
	dimNear = 24.0
	dimStep = 26.0
	dimRoom = dimNear + dimStep + 5
)

// dims writes the lengths along the foot of the room and up its right side.
func (p *page) dims(boxes []box, w, d float64) {
	t := p.wall()
	for _, across := range []bool{true, false} {
		long, x, y := d, p.x0+w*p.s+t, p.y0
		if across {
			long, x, y = w, p.x0, p.y0+d*p.s+t
		}
		p.f(`<g transform="translate(%s %s)">`, n(x), n(y))
		near := lettered(chainOf(boxes, long, across), p.s, 6.6)
		off := dimNear
		if readable(near) {
			p.dimension(near, off, across)
			off += dimStep
		}
		p.dimension(lettered([]run{{0, long, false}}, p.s, 6.6), off, across)
		p.f("</g>\n")
	}
}

// dimension draws one line of lengths, off from the wall: the line, a thin one out to it at each cut, a
// short stroke aslant where they meet, and the numbers, up the right side read from the right.
func (p *page) dimension(ls []letter, off float64, across bool) {
	at := func(u, v float64) string {
		if across {
			return n(u) + " " + n(v)
		}
		return n(v) + " " + n(u)
	}
	cuts := []float64{ls[0].from * p.s}
	for _, l := range ls {
		cuts = append(cuts, l.to*p.s)
	}
	lean := 3.5
	if across {
		lean = -lean
	}
	var thin, ends strings.Builder
	fmt.Fprintf(&thin, "M%sL%s", at(cuts[0], off), at(cuts[len(cuts)-1], off))
	for _, u := range cuts {
		fmt.Fprintf(&thin, "M%sL%s", at(u, 5), at(u, off+5))
		fmt.Fprintf(&ends, "M%sL%s", at(u-3.5, off-lean), at(u+3.5, off+lean))
	}
	p.f(`<path d="%s" fill="none" stroke="%s" stroke-width=".8"/><path d="%s" fill="none" stroke="%s" stroke-width="1.5"/>`, thin.String(), dimLine, ends.String(), ink2)
	for _, l := range ls {
		if l.side == "" {
			continue
		}
		v := off - 5
		if l.side == "under" {
			v = off + 13
		}
		if across {
			p.text(l.at, v, 11, ink2, "middle", ` font-family='`+mono+`'`, l.text)
		} else {
			p.text(0, 0, 11, ink2, "middle", fmt.Sprintf(` font-family='%s' transform="translate(%s %s) rotate(-90)"`, mono, n(v), n(l.at)), l.text)
		}
	}
}
