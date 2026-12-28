package plandraw

import (
	"encoding/json"
	"math"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The lengths of a plan are the page's: both are held to the same cases.
func TestLengthsAsThePageHasThem(t *testing.T) {
	raw, err := os.ReadFile("../../web/src/lib/dims.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	type at struct{ X, Y, W, D float64 }
	var c struct {
		Rows []struct {
			Name    string
			Racks   []at
			Cooling []at
			Want    int
		}
		Chains []struct {
			Name  string `json:"name"`
			Boxes []at
			Long  float64
			Axis  string
			Want  [][2]any
		}
		Letters []struct {
			Name     string
			Chain    int
			S        float64
			Letter   float64
			Want     []string
			Readable bool
		}
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	boxes := func(all []at) (out []box) {
		for _, b := range all {
			out = append(out, box{b.X, b.Y, b.W, b.D})
		}
		return out
	}
	chain := func(k int) []run {
		return chainOf(boxes(c.Chains[k].Boxes), c.Chains[k].Long, c.Chains[k].Axis == "x")
	}
	if len(c.Rows) < 6 || len(c.Chains) < 9 || len(c.Letters) < 3 {
		t.Fatalf("%d, %d and %d cases", len(c.Rows), len(c.Chains), len(c.Letters))
	}
	for _, want := range c.Rows {
		if got := len(withInRow(boxes(want.Racks), boxes(want.Cooling))) - len(want.Racks); got != want.Want {
			t.Errorf("%s: %d, want %d", want.Name, got, want.Want)
		}
	}
	for k, want := range c.Chains {
		got := [][2]any{}
		for _, r := range chain(k) {
			got = append(got, [2]any{r.full, math.Round((r.to-r.from)*10) / 10})
		}
		if !reflect.DeepEqual(got, want.Want) {
			t.Errorf("%s: %v, want %v", want.Name, got, want.Want)
		}
	}
	for _, want := range c.Letters {
		ls := lettered(chain(want.Chain), want.S, want.Letter)
		var got []string
		for _, l := range ls {
			got = append(got, l.side)
		}
		if !reflect.DeepEqual(got, want.Want) || readable(ls) != want.Readable {
			t.Errorf("%s: %q, readable %v", want.Name, got, readable(ls))
		}
	}
	// None of them goes past the end of the room, whatever the scale.
	for k := range c.Chains {
		for s := 0.004; s < 0.2; s *= 1.1 {
			end := c.Chains[k].Long * s
			for _, l := range lettered(chain(k), s, 6.6) {
				if l.side == "under" && end > l.wide+8 && math.Min(l.at, end-l.at)-l.wide/2 < 3.9 {
					t.Errorf("%s at %.3f: %s stands at %.1f of %.1f", c.Chains[k].Name, s, l.text, l.at, end)
				}
			}
		}
	}
	for mm, want := range map[float64]string{450: "450", 1000: "1,000", 1205.4: "1,205", 12000: "12,000", 1234567: "1,234,567"} {
		if got := millimetres(mm); got != want {
			t.Errorf("%v is %s, want %s", mm, got, want)
		}
	}
}

// The picture has them beside the walls, and without them when they are left out.
func TestDrawLengths(t *testing.T) {
	p := hall()
	words := read(t, Draw(p))
	// The room of 9 by 6 metres, and its racks from 600 mm on: the middle one lies on its side.
	for _, want := range []string{"9,000", "6,000", "치수 (mm)"} {
		if !strings.Contains("\n"+words+"\n", "\n"+want+"\n") {
			t.Errorf("the picture does not say %s", want)
		}
	}
	p.Hide = []string{"dims"}
	if words = read(t, Draw(p)); strings.Contains(words, "9,000") || strings.Contains(words, "치수") {
		t.Error("left out, the lengths are still there")
	}
}

// The bar of the scale stays in its field of the block at the foot, whatever the size of the room, and is
// longer on a large sheet.
func TestScaleBar(t *testing.T) {
	bar := regexp.MustCompile(`<path d="M([\d.]+) [\d.]+v5h([\d.]+)v-5"[^>]*/>\s*<text x="([\d.]+)"[^>]*>([^<]+)</text>\s*<text x="([\d.]+)"`)
	for _, c := range []struct {
		wide, deep int64
		says       string
	}{{2400, 3000, "500 mm"}, {12000, 9000, "1 m"}, {48000, 30000, "5 m"}} {
		p := hall()
		p.Racks, p.Objects = nil, nil
		p.Room.WidthMM, p.Room.DepthMM = c.wide, c.deep
		m := bar.FindStringSubmatch(string(Draw(p)))
		if m == nil {
			t.Fatalf("%d x %d: no bar", c.wide, c.deep)
		}
		at := func(i int) float64 { v, _ := strconv.ParseFloat(m[i], 64); return v }
		// The date begins 18 px into the field after it.
		if m[4] != c.says || at(1)+at(2) >= at(3) || at(3)+width(m[4], 12) > at(5)-18 {
			t.Errorf("%d x %d: a bar of %s from %v, %v long, its words at %v and the date at %v", c.wide, c.deep, m[4], at(1), at(2), at(3), at(5))
		}
	}
}
