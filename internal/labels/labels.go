// Package labels draws labels to print and stick on cables, racks and devices: a name in large
// letters, a few lines under it, and a QR code of the thing's page if asked for, all to the size
// of the label in millimeters. A page of them is made for a browser to print.
package labels

import (
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/qr"
)

// Sizes are the smallest and largest labels drawn, in millimeters: under 10 mm no line can be read
// and no code scanned, and over 300 mm is no label any more.
const (
	MinMM = 10
	MaxMM = 300
)

// Label is what one label says.
type Label struct {
	// Title is the first line, the largest: a cable's number, a rack's or a device's name.
	Title string
	// Lines go under it, smaller.
	Lines []string
	// QR is the address the code holds; no code is drawn without one.
	QR string
}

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

// font is the letters of a label: one whose letters are all as wide is measured without a
// browser, from the number of letters.
const font = "DejaVu Sans Mono, Menlo, Consolas, Liberation Mono, monospace"

// width is how many letters wide a text is set in that font: a Hangul syllable takes the room of
// two Latin letters.
func width(s string) float64 {
	var n float64
	for _, r := range s {
		if r >= 0x1100 && (r <= 0x115f || r >= 0x2e80) {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// row is a line as it is set: a line of the label, or a part of a long one; gap is whether the
// space between two lines goes before it (not before the parts after the first).
type row struct {
	text string
	gap  bool
}

// split splits the widest row that has a space in two; ok is false when none has.
func split(rows []row) ([]row, bool) {
	at := -1
	for i, r := range rows {
		if _, _, ok := halves(r.text); ok && (at < 0 || width(r.text) > width(rows[at].text)) {
			at = i
		}
	}
	if at < 0 {
		return rows, false
	}
	a, b, _ := halves(rows[at].text)
	out := append(append(append([]row{}, rows[:at]...), row{a, rows[at].gap}, row{b, false}), rows[at+1:]...)
	return out, true
}

// halves splits a line at the space that leaves its two parts nearest in width; ok is false for a
// line with no space inside it.
func halves(line string) (string, string, bool) {
	best, at := -1.0, -1
	for i, r := range line {
		if r != ' ' {
			continue
		}
		left, right := strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+1:])
		if left == "" || right == "" {
			continue
		}
		if w := max(width(left), width(right)); best < 0 || w < best {
			best, at = w, i
		}
	}
	if at < 0 {
		return line, "", false
	}
	return strings.TrimSpace(line[:at]), strings.TrimSpace(line[at+1:]), true
}

// mm writes a length in as few figures as it takes.
func mm(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// round keeps a length to the hundredth of a millimeter, finer than any printer.
func round(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}

// SVG draws a label at its size, black on white. The title takes half again the height of a line
// and the code the label's height at its left. The lines are set as large as the height allows,
// a long one on two where that sets them larger, smaller where one is still too long for the width,
// and pressed together only where even the smallest size is too long: a label is printed whole,
// and not cut short.
func SVG(l Label, size Size) (string, error) {
	if err := size.Check(); err != nil {
		return "", err
	}
	w, h := size.W, size.H
	// The margin grows with the label, from a millimeter on the smallest to three.
	m := round(min(max(min(w, h)*0.06, 1), 3))
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%smm" height="%smm" viewBox="0 0 %s %s">`, mm(w), mm(h), mm(w), mm(h))
	fmt.Fprintf(&b, `<title>%s</title><rect width="%s" height="%s" fill="#fff"/>`, html.EscapeString(l.Title), mm(w), mm(h))
	x := m
	if l.QR != "" {
		code, err := qr.Encode(l.QR)
		if err != nil {
			return "", fmt.Errorf("the address of the code: %w", err)
		}
		// As tall as the label, but never more than two fifths of its width: the words need the rest.
		side := round(min(h-2*m, w*0.4))
		if w-side-3*m >= 8 {
			n := float64(code.Side())
			fmt.Fprintf(&b, `<svg x="%s" y="%s" width="%s" height="%s" viewBox="0 0 %s %s" shape-rendering="crispEdges"><path fill="#000" d="%s"/></svg>`,
				mm(m), mm(round((h-side)/2)), mm(side), mm(side), mm(n), mm(n), code.Path())
			x = round(m + side + m)
		}
	}
	room := w - x - m
	// fits is the size at which a text fills the width, as a letter of the font is three fifths of
	// its size wide.
	fits := func(text string) float64 {
		if n := width(text); n > 0 {
			return room / (n * 0.6)
		}
		return h
	}
	// A line too long for the width at a good size is wrapped, split at the space nearest its
	// middle, before the lines are made smaller: pressed onto one, "to A02 U42 sw-a2-tor
	// Ethernet54" came out at about 4 points. The widest row is split again and again, while there
	// is one to split and room for another row, and the rows that set the lines largest are taken.
	rows := make([]row, len(l.Lines))
	for i, line := range l.Lines {
		rows[i] = row{line, true}
	}
	var unit, body float64
	try := rows
	for k := 0; ; k++ {
		// The heights of the rows in parts: the title one and a half, each row one, and a fifth of
		// a row before each line of the label (none before the rest of a wrapped one).
		parts := 1.5 + float64(len(try)) + 0.2*float64(len(l.Lines))
		u := (h - 2*m) / parts
		size := u
		for _, r := range try {
			size = min(size, fits(r.text))
		}
		if k == 0 || size > body+0.01 {
			rows, unit, body = try, u, size
		}
		// Once the height and not the width holds the rows back, another row only makes them
		// smaller; so does one that leaves the rows lower than the smallest size.
		if size >= u-0.001 || u < 1.8 || k >= 32 {
			break
		}
		next, ok := split(try)
		if !ok {
			break
		}
		try = next
	}
	if len(l.Lines) == 0 {
		unit = (h - 2*m) / 1.5
	}
	// The lines share one size, so that they stand as a block, but not under 1.8 mm (about 5
	// points), which a label printer still prints readably. The title is never smaller than the
	// lines.
	body = max(body, min(1.8, unit))
	title := max(min(unit*1.5, fits(l.Title)), min(body, unit*1.5))
	y := m
	put := func(text string, slot, size float64, bold bool) {
		// The baseline is four fifths down the line's slot: what hangs under it stays on the label.
		y += slot
		base := round(y - slot*0.2)
		weight := ""
		if bold {
			weight = ` font-weight="700"`
		}
		fmt.Fprintf(&b, `<text x="%s" y="%s" font-family="%s" font-size="%s"%s fill="#000"`, mm(x), mm(base), font, mm(round(size)), weight)
		// Still too long at the smallest size, the letters are pressed into the width.
		if width(text)*size*0.6 > room+0.01 {
			fmt.Fprintf(&b, ` textLength="%s" lengthAdjust="spacingAndGlyphs"`, mm(round(room)))
		}
		fmt.Fprintf(&b, `>%s</text>`, html.EscapeString(text))
	}
	put(l.Title, unit*1.5, title, true)
	for _, r := range rows {
		if r.gap {
			y += unit * 0.2
		}
		put(r.text, unit, body, false)
	}
	b.WriteString(`</svg>`)
	return b.String(), nil
}

// Page is a page of labels for a browser to print. With sheet, they stand side by side on A4
// paper, 2 mm apart, for labels cut from a sheet or by hand; without it, each is a page of its
// own size, as a label printer takes them.
func Page(title string, svgs []string, size Size, sheet bool) (string, error) {
	if err := size.Check(); err != nil {
		return "", err
	}
	if len(svgs) == 0 {
		return "", errors.New("no labels")
	}
	page := fmt.Sprintf("@page { size: %smm %smm; margin: 0; }", mm(size.W), mm(size.H))
	flow := ".labels { display: block; } .labels > div { break-after: page; }"
	if sheet {
		page = "@page { size: A4; margin: 10mm; }"
		flow = ".labels { display: flex; flex-wrap: wrap; gap: 2mm; } .labels > div { break-inside: avoid; }"
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(html.EscapeString(title))
	b.WriteString("</title><style>")
	b.WriteString(page)
	b.WriteString(" html, body { margin: 0; background: #fff; } ")
	b.WriteString(flow)
	fmt.Fprintf(&b, " .labels > div { width: %smm; height: %smm; overflow: hidden; } .labels svg { display: block; }", mm(size.W), mm(size.H))
	b.WriteString(" @media screen { body { padding: 10mm; background: #eee; } .labels { display: flex; flex-wrap: wrap; gap: 4mm; } .labels > div { outline: 1px solid #aaa; } }")
	b.WriteString("</style></head><body><div class=\"labels\">\n")
	for _, s := range svgs {
		if !utf8.ValidString(s) || !strings.HasPrefix(s, "<svg") {
			return "", errors.New("a label is no SVG")
		}
		b.WriteString("<div>")
		b.WriteString(s)
		b.WriteString("</div>\n")
	}
	b.WriteString("</div></body></html>\n")
	return b.String(), nil
}
