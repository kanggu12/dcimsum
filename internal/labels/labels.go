// Package labels draws labels to print and stick on cables, racks and devices: lines of words, a QR code, a barcode and a
// picture, to the size of the label in millimeters. A label is drawn as an SVG image for a browser to print, or in ZPL,
// the language of most label printers.
package labels

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/qr"
)

// Sizes are the smallest and largest labels drawn, in millimeters: under 10 mm no line can be read
// and no code scanned, and over 300 mm is no label any more.
const (
	MinMM = 10
	MaxMM = 300
)

// Size is a label's width and height in millimeters.
type Size struct {
	W, H float64
}

// Check says what is wrong with a size, nil when nothing is.
func (s Size) Check() error {
	if s.W < MinMM || s.H < MinMM || s.W > MaxMM || s.H > MaxMM {
		return fmt.Errorf("a label is %d to %d mm wide and tall", MinMM, MaxMM)
	}
	return nil
}

// Picture is a logo: a PNG or a JPEG. One of them is on all labels of a run, which are drawn one after the other.
type Picture struct {
	Type string
	Data []byte
	// Its size, of which only the shape counts.
	W, H int64
	// inks are the dots that it was made into, by the size.
	inks map[[2]int]string
}

// Drawing is a label as it is set: what stands on it, where, in millimeters.
type Drawing struct {
	Size
	// Words are its lines, as they read.
	Words []string
	// Codes are what its QR code and its barcode hold.
	Codes []string
	// LeftOut are the parts that there was no room for, or that cannot be drawn: qr, barcode, logo.
	LeftOut []string
	// Tight are the lines whose letters are pressed so narrow that they are hard to read.
	Tight []string
	marks []mark
}

// kinds of marks
const (
	ofWords = iota
	ofCode
	ofBars
	ofPicture
	ofFrame
)

// mark is one thing on a label. The words have their baseline at y, and x is their left end, or their middle.
type mark struct {
	kind         int
	x, y, w, h   float64
	text         string
	size         float64
	bold, mono   bool
	middle, held bool
	code         qr.Code
	bars         []bool
	picture      *Picture
}

// row is a line as it is set: a line of the label, or a part of a long one. factor is how large it is beside a normal
// one; gap is whether the space between two lines goes before it (not before the parts after the first).
type row struct {
	text   string
	factor float64
	bold   bool
	gap    bool
}

var factors = map[string]float64{"small": 0.75, "": 1, "normal": 1, "large": 1.5, "huge": 2.4}

// The least that is still read and printed well: letters of about 5 points, a bar of a barcode and a module of a QR code.
const (
	leastLetters = 1.8
	leastBar     = 0.165
	leastModule  = 0.2
)

// Draw sets a label. The lines are set as large as their room allows, a long one on two where that sets them larger,
// smaller where one is still too long, and pressed together only where even the smallest size is too long: a label is
// printed whole, and not cut short. With dpi, the dots of the printer to an inch, the codes stand on whole dots.
func Draw(d *model.LabelDesign, values map[string]string, logo *Picture, dpi int) (*Drawing, error) {
	out := &Drawing{Size: Size{d.WidthMM, d.HeightMM}}
	if err := out.Check(); err != nil {
		return nil, err
	}
	var rows []row
	for _, l := range d.Lines {
		if text := Fill(l.Text, values); text != "" {
			out.Words = append(out.Words, text)
			rows = append(rows, row{text: text, factor: factors[l.Size], bold: l.Bold, gap: len(rows) > 0})
		}
	}
	times := max(int(d.Repeat), 1)
	// Repeated so often that a part would be lower than the smallest label, it is repeated less.
	for times > 1 && d.HeightMM/float64(times) < 6 {
		times--
	}
	part := d.HeightMM / float64(times)
	for i := range times {
		out.set(d, rows, values, logo, dpi, part*float64(i), part)
	}
	if d.Border {
		out.marks = append(out.marks, mark{kind: ofFrame, x: 0.5, y: 0.5, w: d.WidthMM - 1, h: d.HeightMM - 1, size: 0.3})
	}
	return out, nil
}

// whole is a length in whole dots of the printer, the next lower one.
func whole(v float64, dpi int) float64 {
	if dpi <= 0 {
		return v
	}
	dot := 25.4 / float64(dpi)
	return float64(int(v/dot+1e-6)) * dot
}

// left notes a part that is not on the label.
func (o *Drawing) left(what string) {
	if !slices.Contains(o.LeftOut, what) {
		o.LeftOut = append(o.LeftOut, what)
	}
}

// set sets all of a label into a band of it, from y on and h tall.
func (o *Drawing) set(d *model.LabelDesign, rows []row, values map[string]string, logo *Picture, dpi int, y0, h float64) {
	w := o.W
	// The margin grows with the label, from a millimeter on the smallest to three.
	m := round(min(max(min(w, h)*0.06, 1), 3))
	if d.Border {
		m += 0.8
	}
	top, foot, left, right := y0+m, y0+h-m, m, w-m

	if text := Fill(d.Barcode, values); text != "" {
		if high := min(max(h*0.28, 4.5), 16); !o.barcode(text, d.Border, dpi, left, right, top, foot, high) {
			o.left("barcode")
		} else {
			foot -= high + max(m*0.7, 0.8)
		}
	}
	if text := Fill(d.QR, values); text != "" {
		code, err := qr.Encode(text)
		// As tall as its room, but never more than two fifths of the width: the words need the rest.
		side := min(foot-top, w*0.4)
		var n float64
		if err == nil {
			n = float64(code.Side())
			side = whole(side/n, dpi) * n
		}
		if err != nil || side/n < leastModule || len(rows) > 0 && w-side-3*m < 8 {
			o.left("qr")
		} else {
			at := mark{kind: ofCode, x: round(left), y: round((top + foot - side) / 2), w: round(side), h: round(side), code: code}
			switch {
			case len(rows) == 0 && logo == nil:
				at.x = round((w - side) / 2)
			case d.QRSide == "right":
				at.x = round(right - side)
				right -= side + m
			default:
				left += side + m
			}
			o.marks = append(o.marks, at)
			if y0 == 0 {
				o.Codes = append(o.Codes, text)
			}
		}
	}
	// The logo stands beside the first lines, which make room for it. Without any it has the room to itself.
	var beside, below float64
	if logo != nil && logo.W > 0 && logo.H > 0 {
		high, most := min((foot-top)*0.36, 14), (right-left)*0.38
		if len(rows) == 0 {
			high, most = foot-top, right-left
		}
		long := high * float64(logo.W) / float64(logo.H)
		if long > most {
			long, high = most, high*most/long
		}
		if high < 2.5 || long < 2.5 {
			o.left("logo")
		} else {
			at := mark{kind: ofPicture, x: round(right - long), y: round(top), w: round(long), h: round(high), picture: logo}
			switch {
			case len(rows) == 0:
				at.x, at.y = round((left+right-long)/2), round((top+foot-high)/2)
			case d.LogoSide == "left":
				at.x = round(left)
			}
			o.marks = append(o.marks, at)
			beside, below = long+m, top+high
		}
	}
	if len(rows) > 0 {
		o.words(d, rows, left, right, top, foot, beside, below)
	}
}

// barcode sets a barcode along the foot, high tall, with what it holds under it where there is room for that.
func (o *Drawing) barcode(text string, border bool, dpi int, left, right, top, foot, high float64) bool {
	bars, err := code128(text)
	if err != nil || foot-top-high < 4 {
		return false
	}
	// The white on either side that a reader needs is there already in the margin.
	room := o.W
	if border {
		room = right - left
	}
	bar := whole(min(room/float64(len(bars)+2*quiet), 0.5), dpi)
	if bar < leastBar {
		return false
	}
	long := bar * float64(len(bars))
	words := 0.0
	if high >= 6.5 {
		words = min(max(high*0.3, leastLetters), 3.2)
	}
	o.marks = append(o.marks, mark{kind: ofBars, x: round((o.W - long) / 2), y: round(foot - high), w: long, h: round(high - words), bars: bars})
	if words > 0 {
		size := min(words*0.95, long/width(text, true, false))
		o.marks = append(o.marks, mark{kind: ofWords, x: round(o.W / 2), y: round(foot - words*0.12), size: round(size), text: text, mono: true, middle: true})
	}
	if top < foot && !slices.Contains(o.Codes, text) {
		o.Codes = append(o.Codes, text)
	}
	return true
}

// words sets the lines into their room. beside is what the logo takes of it, down to below.
func (o *Drawing) words(d *model.LabelDesign, rows []row, left, right, top, foot, beside, below float64) {
	mono := d.Font == "mono"
	lines := len(rows)
	high := foot - top
	// The heights of the rows in parts, with a fifth of a row before each line but the first (none before the rest of a
	// wrapped one), and from that the height of a normal row.
	unitOf := func(rows []row) float64 {
		parts := 0.2 * float64(lines-1)
		for _, r := range rows {
			parts += r.factor
		}
		return high / parts
	}
	// roomOf is the width each row has: less beside the logo.
	roomOf := func(rows []row, unit float64) []float64 {
		out := make([]float64, len(rows))
		y := top
		for i, r := range rows {
			if r.gap {
				y += unit * 0.2
			}
			if out[i] = right - left; beside > 0 && y < below {
				out[i] -= beside
			}
			y += unit * r.factor
		}
		return out
	}
	fits := func(r row, room float64) float64 { return room / max(width(r.text, mono, r.bold), 0.01) }

	// A line too long for the width at a good size is wrapped, split at the space nearest its middle, before the lines are
	// made smaller: pressed onto one, "to A02 U42 sw-a2-tor Ethernet54" came out at about 4 points. The widest row is split
	// again and again, while there is one to split and room for another row, and the rows that set the lines largest are
	// taken. The large lines are names, which stay in one.
	unit := unitOf(rows)
	best, body := rows, 0.0
	for k, try := 0, rows; ; k++ {
		u := unitOf(try)
		room := roomOf(try, u)
		size, widest := u, -1
		for i, r := range try {
			if r.factor > 1 {
				continue
			}
			size = min(size, fits(r, room[i])/r.factor)
			if _, _, ok := halves(r.text, mono, r.bold); ok && (widest < 0 || fits(r, room[i])/r.factor < fits(try[widest], room[widest])/try[widest].factor) {
				widest = i
			}
		}
		// A little larger is not worth it: "S/N" alone on a line reads worse than all of it a size down. Under what a
		// printer still prints well every bit is.
		if more := size > body+0.01; k == 0 || more && (size > body*1.2 || body < 1.4*leastLetters) {
			best, unit, body = try, u, size
		}
		// Once the height and not the width holds the rows back, another row only makes them smaller; so does one that
		// leaves the rows lower than the smallest size.
		if size >= u-0.001 || u < leastLetters || k >= 32 || widest < 0 {
			break
		}
		r := try[widest]
		a, b, _ := halves(r.text, mono, r.bold)
		try = slices.Concat(try[:widest], []row{{a, r.factor, r.bold, r.gap}, {b, r.factor, r.bold, false}}, try[widest+1:])
	}
	rows = best
	room := roomOf(rows, unit)
	// The lines of one size share it, so that they stand as a block, but not under what a printer still prints well. The
	// large ones are never smaller than the normal.
	body = max(body, min(leastLetters, unit))
	large := map[float64]float64{}
	for i, r := range rows {
		if r.factor > 1 {
			size := max(min(unit*r.factor, fits(r, room[i])), min(body, unit*r.factor))
			if was, ok := large[r.factor]; !ok || size < was {
				large[r.factor] = size
			}
		}
	}
	sizeOf := func(r row) float64 {
		if r.factor > 1 {
			return large[r.factor]
		}
		return max(body*r.factor, min(leastLetters, unit*r.factor))
	}
	// Rows that the width holds back leave some of their height: they stand together in the middle, and not apart over all
	// of it. Beside a logo each stays where its room was reckoned.
	slots := make([]float64, len(rows))
	var all float64
	for i, r := range rows {
		slots[i] = unit * r.factor
		if beside == 0 {
			slots[i] = min(slots[i], sizeOf(r)*1.3)
		}
		if all += slots[i]; r.gap {
			all += unit * 0.2
		}
	}
	y := top
	if beside == 0 {
		y += max(0, (high-all)/2)
	}
	for i, r := range rows {
		if r.gap {
			y += unit * 0.2
		}
		size := sizeOf(r)
		at := mark{kind: ofWords, x: round(left), y: round(y + (slots[i]-size)/2 + size*0.8), size: round(size), text: r.text, bold: r.bold, mono: mono}
		if beside > 0 && y < below && d.LogoSide == "left" {
			at.x = round(left + beside)
		}
		if d.Align == "center" {
			at.middle = true
			at.x = round(at.x + room[i]/2)
		}
		// Still too long at the smallest size, the letters are pressed into the width.
		if need := width(r.text, mono, r.bold) * size; need > room[i]+0.01 {
			at.w, at.held = round(room[i]), true
			if room[i] < need*2/3 && !slices.Contains(o.Tight, r.text) {
				o.Tight = append(o.Tight, r.text)
			}
		} else if !mono {
			at.w = round(need)
		}
		o.marks = append(o.marks, at)
		y += slots[i]
	}
}

// mm writes a length in as few figures as it takes.
func mm(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// round keeps a length to the hundredth of a millimeter, finer than any printer.
func round(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// SVG is the label as an image, black on white.
func (o *Drawing) SVG() string { return o.svg(nil, "") }

// svg is that, with its pictures in it, or by the names that they have in the page around it. id is what it is called there.
func (o *Drawing) svg(named map[*Picture]string, id string) string {
	var b strings.Builder
	w, h := mm(o.W), mm(o.H)
	if id != "" {
		id = ` id="` + id + `"`
	}
	fmt.Fprintf(&b, `<svg%s xmlns="http://www.w3.org/2000/svg" width="%smm" height="%smm" viewBox="0 0 %s %s">`, id, w, h, w, h)
	if len(o.Words) > 0 {
		fmt.Fprintf(&b, `<title>%s</title>`, html.EscapeString(o.Words[0]))
	}
	fmt.Fprintf(&b, `<rect width="%s" height="%s" fill="#fff"/>`, w, h)
	for _, m := range o.marks {
		switch m.kind {
		case ofCode:
			n := m.code.Side()
			fmt.Fprintf(&b, `<svg x="%s" y="%s" width="%s" height="%s" viewBox="0 0 %d %d" shape-rendering="crispEdges"><path fill="#000" d="%s"/></svg>`, mm(m.x), mm(m.y), mm(m.w), mm(m.h), n, n, m.code.Path())
		case ofBars:
			fmt.Fprintf(&b, `<svg x="%s" y="%s" width="%s" height="%s" viewBox="0 0 %d 1" preserveAspectRatio="none" shape-rendering="crispEdges"><path fill="#000" d="`, mm(m.x), mm(m.y), mm(round(m.w*100)/100), mm(m.h), len(m.bars))
			for i := 0; i < len(m.bars); i++ {
				if !m.bars[i] {
					continue
				}
				run := 1
				for i+run < len(m.bars) && m.bars[i+run] {
					run++
				}
				fmt.Fprintf(&b, "M%d 0h%dv1h-%dz", i, run, run)
				i += run
			}
			b.WriteString(`"/></svg>`)
		case ofPicture:
			if name := named[m.picture]; name != "" {
				fmt.Fprintf(&b, `<use x="%s" y="%s" width="%s" height="%s" href="#%s"/>`, mm(m.x), mm(m.y), mm(m.w), mm(m.h), name)
				continue
			}
			fmt.Fprintf(&b, `<image x="%s" y="%s" width="%s" height="%s" href="data:%s;base64,%s"/>`, mm(m.x), mm(m.y), mm(m.w), mm(m.h), m.picture.Type, base64.StdEncoding.EncodeToString(m.picture.Data))
		case ofFrame:
			fmt.Fprintf(&b, `<rect x="%s" y="%s" width="%s" height="%s" rx="0.8" fill="none" stroke="#000" stroke-width="%s"/>`, mm(m.x), mm(m.y), mm(m.w), mm(m.h), mm(m.size))
		case ofWords:
			font := fontSans
			if m.mono {
				font = fontMono
			}
			fmt.Fprintf(&b, `<text x="%s" y="%s" font-family="%s" font-size="%s"`, mm(m.x), mm(m.y), font, mm(m.size))
			if m.bold {
				b.WriteString(` font-weight="700"`)
			}
			if m.middle {
				b.WriteString(` text-anchor="middle"`)
			}
			b.WriteString(` fill="#000"`)
			if m.w > 0 {
				fmt.Fprintf(&b, ` textLength="%s" lengthAdjust="spacingAndGlyphs"`, mm(m.w))
			}
			fmt.Fprintf(&b, `>%s</text>`, html.EscapeString(m.text))
		}
	}
	b.WriteString(`</svg>`)
	return b.String()
}

// Page is a page of labels for a browser to print, copies of each. With sheet, they stand side by side on A4 paper, 2 mm
// apart, for labels cut from a sheet or by hand; without it, each is a page of its own size, as a label printer takes them.
func Page(title string, list []*Drawing, copies int, sheet bool) (string, error) {
	if len(list) == 0 {
		return "", errors.New("no labels")
	}
	// The labels of racks may have another size than those of devices: each size has a page of its name.
	var sizes []Size
	for _, d := range list {
		if err := d.Check(); err != nil {
			return "", err
		}
		if !slices.Contains(sizes, d.Size) {
			sizes = append(sizes, d.Size)
		}
	}
	called := func(s Size) string { return strings.ReplaceAll("l"+mm(s.W)+"x"+mm(s.H), ".", "_") }
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(html.EscapeString(title))
	b.WriteString("</title><style>")
	if sheet {
		b.WriteString("@page { size: A4; margin: 10mm; } .labels { display: flex; flex-wrap: wrap; gap: 2mm; } .labels > div { break-inside: avoid; }")
	} else {
		b.WriteString(".labels > div { break-after: page; } .labels > div:last-child { break-after: auto; }")
	}
	for i, s := range sizes {
		if !sheet && i == 0 {
			// For a browser that knows no pages by name.
			fmt.Fprintf(&b, " @page { size: %smm %smm; margin: 0; }", mm(s.W), mm(s.H))
		}
		fmt.Fprintf(&b, " .%s { width: %smm; height: %smm; }", called(s), mm(s.W), mm(s.H))
		if !sheet && len(sizes) > 1 {
			fmt.Fprintf(&b, " @page %s { size: %smm %smm; margin: 0; } .%[1]s { page: %[1]s; }", called(s), mm(s.W), mm(s.H))
		}
	}
	b.WriteString(" html, body { margin: 0; background: #fff; } .labels > div { overflow: hidden; } .labels svg { display: block; }")
	b.WriteString(" @media screen { body { padding: 10mm; background: #eee; } .labels { display: flex; flex-wrap: wrap; gap: 4mm; } .labels > div { outline: 1px solid #aaa; } }")
	b.WriteString("</style></head><body>")
	// A logo is in the page once, and not in every label of it.
	named := map[*Picture]string{}
	for _, d := range list {
		for _, m := range d.marks {
			if m.picture != nil && named[m.picture] == "" {
				name := "logo" + strconv.Itoa(len(named)+1)
				named[m.picture] = name
				fmt.Fprintf(&b, `<svg width="0" height="0" style="position:absolute"><symbol id="%s" viewBox="0 0 %d %d"><image width="%[2]d" height="%[3]d" href="data:%[4]s;base64,%[5]s"/></symbol></svg>`,
					name, m.picture.W, m.picture.H, m.picture.Type, base64.StdEncoding.EncodeToString(m.picture.Data))
			}
		}
	}
	b.WriteString("<div class=\"labels\">\n")
	for i, d := range list {
		id := ""
		if copies > 1 {
			id = "label" + strconv.Itoa(i+1)
		}
		b.WriteString("<div class=\"" + called(d.Size) + "\">" + d.svg(named, id) + "</div>\n")
		if copies > 1 {
			// The copies are drawn from the first one, which is in the page once.
			w, h := mm(d.W), mm(d.H)
			b.WriteString(strings.Repeat(fmt.Sprintf(`<div class="%s"><svg width="%smm" height="%smm" viewBox="0 0 %[2]s %[3]s"><use href="#%[4]s" width="%[2]s" height="%[3]s"/></svg></div>`+"\n", called(d.Size), w, h, id), copies-1))
		}
	}
	b.WriteString("</div></body></html>\n")
	return b.String(), nil
}
