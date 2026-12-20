package qr

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
)

// list is the codes both encoders are held to, this one and the one of the web app, whose own test
// reads the same file. It was written by the one of the web app: codes of every version, under
// each of the eight masks, and of the kinds of address an installation has.
func list(t *testing.T) (out []struct{ Text, Rows string }) {
	t.Helper()
	b, err := os.ReadFile("../../web/src/lib/qr.codes.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// rows writes a code as the list does: a word for each row, four modules to a digit, the last one
// filled up with light ones.
func rows(c Code) string {
	var words []string
	for _, row := range c {
		var word strings.Builder
		for x := 0; x < len(row); x += 4 {
			digit := 0
			for k := range 4 {
				digit <<= 1
				if x+k < len(row) && row[x+k] {
					digit |= 1
				}
			}
			fmt.Fprintf(&word, "%x", digit)
		}
		words = append(words, word.String())
	}
	return strings.Join(words, " ")
}

func TestSameAsTheWebApp(t *testing.T) {
	sizes := map[int]bool{}
	for _, want := range list(t) {
		c, err := Encode(want.Text)
		if err != nil {
			t.Fatalf("%q: %v", want.Text, err)
		}
		sizes[len(c)] = true
		if got := rows(c); got != want.Rows {
			t.Errorf("%q:\n got %s\nwant %s", want.Text, got, want.Rows)
		}
	}
	if len(sizes) != versions {
		t.Errorf("the list has codes of %d versions, want all %d", len(sizes), versions)
	}
}

func TestTooLong(t *testing.T) {
	if c, err := Encode(strings.Repeat("x", 213)); err != nil || len(c) != 57 {
		t.Errorf("213 bytes: %d modules, %v", len(c), err)
	}
	if _, err := Encode(strings.Repeat("x", 214)); err != ErrTooLong {
		t.Errorf("214 bytes: %v", err)
	}
}

// What is drawn is read back module by module, with the light edge round it.
func TestDrawings(t *testing.T) {
	c, err := Encode("https://dcim.example.net/racks/3")
	if err != nil {
		t.Fatal(err)
	}
	side := c.Side()
	if side != len(c)+8 {
		t.Fatalf("drawn %d modules wide, the code has %d", side, len(c))
	}
	same := func(of string, dark func(x, y int) bool) {
		t.Helper()
		for y := range side {
			for x := range side {
				inside := x >= 4 && y >= 4 && x < side-4 && y < side-4
				if want := inside && c[y-4][x-4]; dark(x, y) != want {
					t.Fatalf("%s: module %d,%d is dark: %v, want %v", of, x, y, !want, want)
				}
			}
		}
	}

	var b bytes.Buffer
	// The terminal's: every character with the colors in force, read as a terminal does.
	if err := c.Terminal(&b); err != nil {
		t.Fatal(err)
	}
	var cells [][][2]bool
	for l := range strings.Lines(b.String()) {
		var row [][2]bool
		front, back := "", ""
		for rest := strings.TrimSuffix(l, "\n"); rest != ""; {
			if rest[0] == '\x1b' {
				end := strings.IndexByte(rest, 'm') + 1
				switch code := rest[:end]; code {
				case blackFront, whiteFront:
					front = code
				case blackBack, whiteBack:
					back = code
				case plainAgain:
					front, back = "", ""
				default:
					t.Fatalf("an unknown code %q", code)
				}
				rest = rest[end:]
				continue
			}
			if back == "" {
				t.Fatalf("a character without a color of its own in %q", l)
			}
			if after, ok := strings.CutPrefix(rest, "▄"); ok {
				row, rest = append(row, [2]bool{back == blackBack, front == blackFront}), after
				continue
			}
			row, rest = append(row, [2]bool{back == blackBack, back == blackBack}), strings.TrimPrefix(rest, " ")
		}
		if front+back != "" || len(row) != side {
			t.Fatalf("a line of %d characters that leaves %q on", len(row), front+back)
		}
		cells = append(cells, row)
	}
	same("terminal", func(x, y int) bool { return cells[y/2][x][y%2] })

	b.Reset()
	if err := c.PNG(&b, 3); err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(&b)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds().Dx() != side*3 || img.Bounds().Dy() != side*3 {
		t.Fatalf("the picture is %v", img.Bounds())
	}
	same("picture", func(x, y int) bool {
		// All nine pixels of a module are alike.
		r, _, _, _ := img.At(x*3, y*3).RGBA()
		for i := range 9 {
			if q, _, _, _ := img.At(x*3+i%3, y*3+i/3).RGBA(); q != r {
				t.Fatalf("module %d,%d has two colors", x, y)
			}
		}
		return r == 0
	})

	b.Reset()
	if err := c.SVG(&b, `cn01 & "two" <b>`); err != nil {
		t.Fatal(err)
	}
	var svg struct {
		ViewBox string `xml:"viewBox,attr"`
		Title   string `xml:"title"`
		Path    struct {
			D string `xml:"d,attr"`
		} `xml:"path"`
	}
	if err := xml.Unmarshal(b.Bytes(), &svg); err != nil {
		t.Fatal(err)
	}
	if svg.ViewBox != fmt.Sprintf("0 0 %d %d", side, side) || svg.Title != `cn01 & "two" <b>` {
		t.Errorf("viewBox %q, title %q", svg.ViewBox, svg.Title)
	}
	drawn := map[[2]int]bool{}
	for box := range strings.SplitSeq(strings.TrimPrefix(svg.Path.D, "M"), "M") {
		var x, y, w, back int
		if _, err := fmt.Sscanf(box, "%d %dh%dv1h-%dz", &x, &y, &w, &back); err != nil || w != back {
			t.Fatalf("box %q: %v", box, err)
		}
		for i := range w {
			drawn[[2]int{x + i, y}] = true
		}
	}
	same("drawing", func(x, y int) bool { return drawn[[2]int{x, y}] })
}
