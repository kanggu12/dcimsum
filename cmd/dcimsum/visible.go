package main

import (
	"bytes"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kanggu12/dcimsum/internal/importer"
	"github.com/kanggu12/dcimsum/internal/prose"
)

// visible makes a string the server sent safe to print on a terminal. Anyone who may name a
// device can put control characters in the name, and a terminal acts on them: it clears the
// screen, sets the window's title, or worse. Those, and the marks that turn the direction of the
// text around them, which make one name read as another, are written out as \x1b or \u202e.
func visible(s string) string {
	if utf8.ValidString(s) && !strings.ContainsFunc(s, hidden) {
		return s
	}
	var b strings.Builder
	// Ranging over a string gives U+FFFD for a byte that is not UTF-8, such as a lone 0x9b,
	// which some terminals take as the start of a control sequence.
	for _, r := range s {
		switch {
		case !hidden(r):
			b.WriteRune(r)
		case r < 0x80:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
	}
	return b.String()
}

// cell is visible for a cell of a CSV file, which a spreadsheet must not take for a formula either.
func cell(s string) string { return importer.Guard(visible(s)) }

// inWords is what somebody wrote at length as one line of words, for a row and beside a name.
func inWords(s string) string {
	return visible(strings.Join(strings.Fields(prose.Text(s)), " "))
}

// visibleText is visible for a text of many lines: its line ends and tabs, and the mark at the
// start of a CSV file, stay.
func visibleText(s string) string {
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		end := strings.TrimRight(l, "\r\n")
		cells := strings.Split(end, "\t")
		for j, c := range cells {
			cells[j] = visible(c)
		}
		lines[i] = strings.Join(cells, "\t") + l[len(end):]
	}
	return strings.Join(lines, "")
}

// hidden is whether a terminal acts on r, or r turns the direction of the text around it.
func hidden(r rune) bool {
	return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)
}

// visibleJSON is visible for JSON that Go encoded. Go escapes the control characters below
// 0x20 already, but writes DEL, the C1 controls (0x80 to 0x9f, a terminal's other way to start a
// sequence) and the direction marks as they are; they become \u escapes, which mean the same in
// JSON. They can only stand inside strings there, so the escape is valid where it lands, and the
// newlines of the indentation, below 0x7f, stay.
func visibleJSON(b []byte) []byte {
	if utf8.Valid(b) && !bytes.ContainsFunc(b, func(r rune) bool { return r >= 0x7f && hidden(r) }) {
		return b
	}
	var out bytes.Buffer
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		switch {
		case r == utf8.RuneError && n == 1:
			// A byte that is not UTF-8 is not JSON either; it goes as the mark for one.
			out.WriteString(`\ufffd`)
		case r >= 0x7f && hidden(r):
			fmt.Fprintf(&out, `\u%04x`, r)
		default:
			out.Write(b[:n])
		}
		b = b[n:]
	}
	return out.Bytes()
}

// visibleXML is visible for the SVG the server draws, which has the same characters left to hide
// as JSON has: they become character references, which mean the same.
func visibleXML(b []byte) []byte {
	if !bytes.ContainsFunc(b, func(r rune) bool { return r >= 0x7f && hidden(r) }) {
		return b
	}
	var out bytes.Buffer
	for _, r := range string(b) {
		if r >= 0x7f && hidden(r) {
			fmt.Fprintf(&out, "&#x%x;", r)
			continue
		}
		out.WriteRune(r)
	}
	return out.Bytes()
}
