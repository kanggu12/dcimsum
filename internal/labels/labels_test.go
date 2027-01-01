package labels

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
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

// draw sets a label of lines in the letters that are all as wide, which the numbers in these tests are of.
func draw(t *testing.T, d model.LabelDesign, values map[string]string, dpi int) *Drawing {
	t.Helper()
	if d.Font == "" {
		d.Font = "mono"
	}
	o, err := Draw(&d, values, nil, dpi)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// of is a label with a name and lines under it.
func of(w, h float64, qr, name string, lines ...string) model.LabelDesign {
	d := model.LabelDesign{WidthMM: w, HeightMM: h, QR: qr, Lines: model.LabelLines{{Text: name, Size: "large", Bold: true}}}
	for _, l := range lines {
		d.Lines = append(d.Lines, model.LabelLine{Text: l})
	}
	return d
}

func TestSVG(t *testing.T) {
	const page = "https://dcim.example.com/devices/7"
	svg := draw(t, of(50, 25, "", "A<01> & co", "Hall A, A01 U12", "to spine1 Ethernet1"), nil, 0).SVG()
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
	svg = draw(t, of(50, 25, page, "cn001", strings.Repeat("Ethernet1/1,", 8)+"x"), nil, 0).SVG()
	wellFormed(t, svg)
	if !strings.Contains(svg, `shape-rendering="crispEdges"><path`) || !strings.Contains(svg, `lengthAdjust="spacingAndGlyphs"`) {
		t.Errorf("with a code and a long line: %s", svg)
	}
	// A line too long for the width is wrapped before it is made small or pressed, on as many rows
	// as set it largest: here the line of the far end, on a label of a cable with its code.
	svg = draw(t, of(50, 25, page, "P-0002", "pp-hall-b F1", "to A02 U42 sw-a2-tor Ethernet54"), nil, 0).SVG()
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
	svg = draw(t, of(50, 25, "", "A01", "Hall A, row A", "42 U"), nil, 0).SVG()
	if strings.Count(svg, "<text") != 3 {
		t.Errorf("short lines wrapped: %s", svg)
	}
	// On a label too narrow for both, the words win, and it is said.
	o := draw(t, of(12, 30, page, "cn001"), nil, 0)
	if strings.Contains(o.SVG(), "<path") || !slices.Equal(o.LeftOut, []string{"qr"}) {
		t.Errorf("a code on a label with no room for words: %v %s", o.LeftOut, o.SVG())
	}
	for _, s := range []Size{{W: 9, H: 20}, {W: 20, H: 301}, {}} {
		if _, err := Draw(&model.LabelDesign{WidthMM: s.W, HeightMM: s.H}, nil, nil, 0); err == nil {
			t.Errorf("%v drawn", s)
		}
	}
}

func TestFill(t *testing.T) {
	v := map[string]string{"name": "cn001", "serial": "", "model": "R760", "field.owner": "ops", "rack": "A01", "unit": ""}
	for text, want := range map[string]string{
		"{name}": "cn001", "S/N {serial}": "", "S/N {serial}{name}": "S/N cn001", "{model}, {serial}": "R760", "{serial}  {model}": "R760",
		"{rack} {unit} of {name}": "A01 of cn001", "Owner: {field.owner}": "Owner: ops", "Property of IT": "Property of IT", "{unknown}": "", "{ name}": "{ name}", "{Name}": "{Name}",
	} {
		if got := Fill(text, v); got != want {
			t.Errorf("%q is %q, not %q", text, got, want)
		}
	}
}

// What is on a label stays on it, whatever it says and whatever its size, and no two things lie over each other.
func TestStaysOnLabel(t *testing.T) {
	values := map[string]string{"name": "gpu-server-17", "serial": "SN-0012345", "asset_tag": "A-004417", "place": "Hall A, A01 U12", "model": "Example EX-8800", "page": "https://dcim.example.com/devices/417"}
	// A common one, and two that are nothing but a line.
	logos := []*Picture{{Type: "image/png", W: 300, H: 100}, {Type: "image/png", W: 2000, H: 1}, {Type: "image/png", W: 1, H: 2000}}
	lines := model.LabelLines{{Text: "{name}", Size: "huge", Bold: true}, {Text: "{model}"}, {Text: "S/N {serial}", Size: "small"}, {Text: "{place}"}, {Text: "서울 서버룸 관리팀", Size: "small"}, {Text: "{nothing}"}}
	for _, size := range []Size{{10, 10}, {25, 12}, {38, 25}, {50, 25}, {62, 29}, {70, 37}, {100, 50}, {25, 76}, {300, 20}, {297, 210}} {
		for _, font := range []string{"sans", "mono"} {
			for i := range 64 {
				d := model.LabelDesign{WidthMM: size.W, HeightMM: size.H, Font: font, Lines: lines[:i%(len(lines)+1)], Border: i&1 > 0, Repeat: int64(1 + i%3)}
				if i&2 > 0 {
					d.QR = "{page}"
				}
				if i&4 > 0 {
					d.Barcode = "{asset_tag}"
				}
				if i&8 > 0 {
					d.Align = "center"
				}
				if i&16 > 0 {
					d.QRSide, d.LogoSide = "right", "left"
				}
				var with *Picture
				if i&32 > 0 {
					with = logos[i%len(logos)]
				}
				o, err := Draw(&d, values, with, 203*(i%2))
				if err != nil {
					t.Fatal(err)
				}
				type box struct {
					what           string
					x0, y0, x1, y1 float64
				}
				var all []box
				for _, m := range o.marks {
					b := box{m.text, m.x, m.y, m.x + m.w, m.y + m.h}
					switch m.kind {
					case ofFrame:
						continue
					case ofWords:
						wide := width(m.text, m.mono, m.bold) * m.size
						if m.held {
							wide = m.w
						}
						if b.x1 = m.x + wide; m.middle {
							b.x0, b.x1 = m.x-wide/2, m.x+wide/2
						}
						// Capitals are about seven tenths of their size tall.
						b.y0, b.y1 = m.y-m.size*0.7, m.y
					}
					if b.x0 < 0 || b.y0 < 0 || b.x1 > size.W+0.02 || b.y1 > size.H+0.02 {
						t.Errorf("%v %+v: %q goes over the edge: %+v", size, d, m.text, b)
					}
					for _, c := range all {
						if b.x0 < c.x1-0.03 && c.x0 < b.x1-0.03 && b.y0 < c.y1-0.03 && c.y0 < b.y1-0.03 {
							t.Errorf("%v %+v: %+v lies over %+v", size, d, b, c)
						}
					}
					all = append(all, b)
				}
				wellFormed(t, o.SVG())
			}
		}
	}
}

// Held against the list of the standard: each value has eleven modules, its bars an even number of them, and no two are
// the same.
// A label of a code or a logo alone has it in the middle, as large as there is room for.
func TestLogoAlone(t *testing.T) {
	d := model.LabelDesign{WidthMM: 50, HeightMM: 25}
	o, err := Draw(&d, nil, &Picture{W: 300, H: 100}, 0)
	if err != nil || len(o.marks) != 1 {
		t.Fatalf("%+v %v", o, err)
	}
	if m := o.marks[0]; m.w < 40 || m.x < 1 || m.x+m.w > 49 || m.x+m.w/2 != 25 || m.y+m.h/2 < 12.4 || m.y+m.h/2 > 12.6 {
		t.Errorf("a logo alone: %+v", m)
	}
}

// What a device says of itself may have any sign in it.
func TestSignsOfNoPicture(t *testing.T) {
	o := draw(t, of(50, 25, "{serial}", "{serial}"), map[string]string{"serial": "SN\x00\x1b[0m\t12\ufffe\xff3"}, 0)
	wellFormed(t, o.SVG())
	if o.Words[0] != "SN [0m 12 3" || o.Codes[0] != "SN [0m 12 3" {
		t.Errorf("%q %q", o.Words, o.Codes)
	}
}

// A code that is too long is left out, and a line that is too long is said to be.
func TestTooLong(t *testing.T) {
	o := draw(t, of(25, 12, "{page}", "{name}"), map[string]string{"name": strings.Repeat("gpu-server-", 8), "page": "https://dcim.example.com/" + strings.Repeat("a", 250)}, 0)
	if !slices.Contains(o.LeftOut, "qr") || len(o.Tight) != 1 || o.Tight[0] != o.Words[0] {
		t.Errorf("left out %q, tight %q", o.LeftOut, o.Tight)
	}
	if o = draw(t, of(50, 25, "", "gpu-server-17", "Hall A, A01 U12"), nil, 0); o.Tight != nil {
		t.Errorf("what fits is tight: %q", o.Tight)
	}
}

func TestCode128(t *testing.T) {
	seen := map[string]bool{}
	for v, p := range patterns[:106] {
		all, dark := 0, 0
		for i, w := range p {
			all += int(w - '0')
			if i%2 == 0 {
				dark += int(w - '0')
			}
		}
		if len(p) != 6 || all != 11 || dark%2 != 0 || seen[p] {
			t.Errorf("value %d: %s", v, p)
		}
		seen[p] = true
	}
	// How many modules: eleven for the start, each letter or pair of digits and the check, and thirteen for the stop.
	for text, values := range map[string]int{"A-0102": 1 + 2 + 1 + 2 + 1, "12": 1 + 1 + 1, "123456": 1 + 3 + 1, "12345": 1 + 2 + 2 + 1, "SN123456": 1 + 2 + 1 + 3 + 1, "SN1234567": 1 + 3 + 1 + 3 + 1, "12a34": 1 + 5 + 1, "123456ab": 1 + 3 + 1 + 2 + 1} {
		bars, err := code128(text)
		if err != nil || len(bars) != values*11+13 || !bars[0] || !bars[len(bars)-1] {
			t.Errorf("%s: %d modules, not %d, %v", text, len(bars), values*11+13, err)
		}
	}
	for _, text := range []string{"", "자산", "a\tb"} {
		if _, err := code128(text); err == nil {
			t.Errorf("%q has a barcode", text)
		}
	}
	// One that does not fit, or cannot be, is left out and said.
	for text, d := range map[string]model.LabelDesign{"A-000000000000000000000017": {WidthMM: 25, HeightMM: 25}, "자산-1": {WidthMM: 100, HeightMM: 50}} {
		d.Barcode, d.Lines = "{asset_tag}", model.LabelLines{{Text: "x"}}
		if o := draw(t, d, map[string]string{"asset_tag": text}, 0); !slices.Equal(o.LeftOut, []string{"barcode"}) || len(o.Codes) > 0 {
			t.Errorf("%s: left out %v, codes %v", text, o.LeftOut, o.Codes)
		}
	}
}

func TestZPL(t *testing.T) {
	d := of(50, 25, "{page}", "{name}", "{place}", "S/N {serial}")
	d.Barcode, d.Border = "{asset_tag}", true
	o := draw(t, d, map[string]string{"name": "cn^001_a", "place": "Hall A, A01 U12", "asset_tag": "A-0102", "page": "https://dcim.example.com/devices/7"}, 203)
	z := o.ZPL(203, "", 3)
	for _, want := range []string{"^XA\n^CI28\n^PW400\n^LL200\n", "^FH^FDcn_5E001_5Fa^FS", "^FDHall A, A01 U12^FS", "^GFA,", "^GB", "^PQ3\n^XZ\n"} {
		if !strings.Contains(z, want) {
			t.Errorf("%q is not in\n%s", want, z)
		}
	}
	if strings.Contains(z, "S/N") || strings.Count(z, "^GFA") != 2 {
		t.Errorf("an empty line, or not the two codes:\n%s", z)
	}
	if z := o.ZPL(300, "E:NANUM.TTF", 1); !strings.Contains(z, "^PW591\n") || !strings.Contains(z, ",E:NANUM.TTF") || strings.Contains(z, "^PQ") {
		t.Errorf("at 300 dots, with a font of the printer:\n%s", z)
	}
	// The dots as ZPL packs them, and back.
	for _, data := range [][]byte{{0xff, 0xff, 0x00, 0x00}, {0x80, 0x01, 0x80, 0x01}, bytes.Repeat([]byte{0xff}, 90), append(bytes.Repeat([]byte{0}, 30), 1)} {
		line := min(len(data), 2)
		if len(data) > 30 || len(data) == 31 {
			line = len(data)
		}
		if got := unpacked(t, packed(data, line), line); !bytes.Equal(got, data) {
			t.Errorf("%x packed as %s is %x", data, packed(data, line), got)
		}
	}
}

// unpacked reads what packed writes.
func unpacked(t *testing.T, s string, line int) []byte {
	t.Helper()
	var all, now string
	n := 0
	for _, c := range s {
		switch {
		case c == ':':
			all += all[len(all)-line*2:]
		case c == ',':
			all += now + strings.Repeat("0", line*2-len(now))
			now = ""
		case c >= 'G' && c <= 'Y':
			n += int(c-'G') + 1
		case c >= 'g' && c <= 'z':
			n += (int(c-'g') + 1) * 20
		default:
			now += strings.Repeat(string(c), max(n, 1))
			n = 0
		}
		if len(now) == line*2 {
			all += now
			now = ""
		}
	}
	out, err := hex.DecodeString(all)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPage(t *testing.T) {
	a, b := draw(t, of(50, 25, "", "one"), nil, 0), draw(t, of(50, 25, "", "two"), nil, 0)
	page, err := Page("labels", []*Drawing{a, b}, 1, false)
	if err != nil {
		t.Fatal(err)
	}
	// One label a page of its own size, for a label printer.
	if !strings.Contains(page, "@page { size: 50mm 25mm; margin: 0; }") || !strings.Contains(page, "break-after: page") || strings.Count(page, "<svg") != 2 {
		t.Errorf("a page a label: %s", page)
	}
	page, _ = Page("labels", []*Drawing{a, b}, 3, true)
	if !strings.Contains(page, "size: A4") || strings.Contains(page, "break-after: page") || strings.Count(page, "<svg") != 6 {
		t.Errorf("on sheets: %s", page)
	}
	// A logo is in it once, and the copies are of the first: a hundred of each are a few lines more.
	logo := &Picture{Type: "image/png", W: 300, H: 100, Data: bytes.Repeat([]byte{1}, 40<<10)}
	var many []*Drawing
	for range 50 {
		d := of(50, 25, "", "one")
		o, err := Draw(&d, nil, logo, 0)
		if err != nil {
			t.Fatal(err)
		}
		many = append(many, o)
	}
	page, _ = Page("labels", many, 100, false)
	if strings.Count(page, "data:image/png") != 1 || strings.Count(page, `class="l50x25"`) != 5000 || len(page) > 2<<20 {
		t.Errorf("%d labels with a logo are %d bytes, with %d logos", strings.Count(page, `class="l50x25"`), len(page), strings.Count(page, "data:image/png"))
	}
	wellFormed(t, page[strings.Index(page, "<body>"):strings.Index(page, "</html>")])
	// Labels of two sizes have pages of two sizes.
	page, _ = Page("labels", []*Drawing{a, draw(t, of(63.5, 38.1, "", "three"), nil, 0)}, 1, false)
	if !strings.Contains(page, "@page l63_5x38_1 { size: 63.5mm 38.1mm; margin: 0; } .l63_5x38_1 { page: l63_5x38_1; }") || !strings.Contains(page, `<div class="l50x25"><svg`) {
		t.Errorf("of two sizes: %s", page)
	}
	if _, err := Page("labels", nil, 1, true); err == nil {
		t.Error("a page of nothing")
	}
}
