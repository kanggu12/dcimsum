package labels

import (
	"encoding/xml"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// wellFormed parses a drawing as XML, as a browser does before it draws it.
func wellFormed(t *testing.T, svg string) {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(svg))
	for {
		_, err := d.Token()
		if err != nil {
			if err == io.EOF {
				return
			}
			t.Fatalf("not well formed: %v\n%s", err, svg)
		}
	}
}

func TestSVG(t *testing.T) {
	svg, err := SVG(Label{Title: "A<01> & co", Lines: []string{"Hall A  A01 U12", "to spine1 Ethernet1"}}, Size{W: 50, H: 25})
	if err != nil {
		t.Fatal(err)
	}
	wellFormed(t, svg)
	if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" width="50mm" height="25mm" viewBox="0 0 50 25">`) {
		t.Errorf("the size: %s", svg[:100])
	}
	// Names are text, never markup.
	if !strings.Contains(svg, "A&lt;01&gt; &amp; co") || strings.Contains(svg, "<01>") {
		t.Errorf("escaped: %s", svg)
	}
	if strings.Contains(svg, "<path") || strings.Contains(svg, "textLength") {
		t.Errorf("a code nobody asked for, or text pressed that fits: %s", svg)
	}
	// A code leaves the words the rest of the width; a long line with no space to wrap at is pressed
	// into it.
	svg, err = SVG(Label{Title: "cn001", Lines: []string{strings.Repeat("Ethernet1/1,", 8)}, QR: "https://dcim.example.com/devices/7"}, Size{W: 50, H: 25})
	if err != nil {
		t.Fatal(err)
	}
	wellFormed(t, svg)
	if !strings.Contains(svg, `shape-rendering="crispEdges"><path`) || !strings.Contains(svg, `lengthAdjust="spacingAndGlyphs"`) {
		t.Errorf("with a code and a long line: %s", svg)
	}
	// A line too long for the width is wrapped before it is made small or pressed, on as many rows
	// as set it largest: here the line of the far end, on a label of a cable with its code.
	svg, _ = SVG(Label{Title: "P-0002", Lines: []string{"pp-hall-b F1", "to A02 U42 sw-a2-tor Ethernet54"}, QR: "https://dcim.example.com/cables/2"}, Size{W: 50, H: 25})
	wellFormed(t, svg)
	if strings.Count(svg, "<text") != 5 || !strings.Contains(svg, ">pp-hall-b F1</text>") || !strings.Contains(svg, ">to A02 U42</text>") || !strings.Contains(svg, ">sw-a2-tor</text>") || !strings.Contains(svg, ">Ethernet54</text>") || strings.Contains(svg, "textLength") {
		t.Errorf("the long line wrapped: %s", svg)
	}
	// Each row at no less than 3 mm, about 9 points: on one line it was pressed to about 4.
	for _, m := range regexp.MustCompile(`font-size="([0-9.]+)"`).FindAllStringSubmatch(svg, -1) {
		if v, _ := strconv.ParseFloat(m[1], 64); v < 3 {
			t.Errorf("a line at %v mm: %s", v, svg)
		}
	}
	// Lines that fit stay on one each.
	svg, _ = SVG(Label{Title: "A01", Lines: []string{"Hall A, row A", "42 U"}}, Size{W: 50, H: 25})
	if strings.Count(svg, "<text") != 3 {
		t.Errorf("short lines wrapped: %s", svg)
	}
	// On a label too narrow for both, the words win.
	svg, _ = SVG(Label{Title: "cn001", QR: "https://dcim.example.com/devices/7"}, Size{W: 12, H: 30})
	if strings.Contains(svg, "<path") {
		t.Errorf("a code on a label with no room for words: %s", svg)
	}
	for _, s := range []Size{{W: 9, H: 20}, {W: 20, H: 301}, {}} {
		if _, err := SVG(Label{Title: "x"}, s); err == nil {
			t.Errorf("%v drawn", s)
		}
	}
}

func TestPage(t *testing.T) {
	a, _ := SVG(Label{Title: "one"}, Size{W: 50, H: 25})
	b, _ := SVG(Label{Title: "two"}, Size{W: 50, H: 25})
	page, err := Page("labels", []string{a, b}, Size{W: 50, H: 25}, false)
	if err != nil {
		t.Fatal(err)
	}
	// One label a page of its own size, for a label printer.
	if !strings.Contains(page, "@page { size: 50mm 25mm; margin: 0; }") || !strings.Contains(page, "break-after: page") || strings.Count(page, "<svg") != 2 {
		t.Errorf("a page a label: %s", page)
	}
	page, _ = Page("labels", []string{a, b}, Size{W: 50, H: 25}, true)
	if !strings.Contains(page, "size: A4") || strings.Contains(page, "break-after: page") {
		t.Errorf("on sheets: %s", page)
	}
	if _, err := Page("labels", []string{"<script>alert(1)</script>"}, Size{W: 50, H: 25}, true); err == nil {
		t.Error("a page of what is no label")
	}
	if _, err := Page("labels", nil, Size{W: 50, H: 25}, true); err == nil {
		t.Error("a page of nothing")
	}
}
