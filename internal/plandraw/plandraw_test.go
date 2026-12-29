package plandraw

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// cases are racks and what they are painted by, shared with the page's own test.
type cases struct {
	About   string             `json:"about"`
	Roles   []model.DeviceRole `json:"roles"`
	Racks   []model.Rack       `json:"racks"`
	Devices []model.Device     `json:"devices"`
	Heat    Heat               `json:"heat"`
	// Want is, for each paint, how each rack looks and the lines of the legend with their counts.
	Want map[string]painted `json:"want"`
	// Tints is, for some of the paints, the colour of each device in its rack.
	Tints map[string][]string `json:"tints"`
}

type painted struct {
	Looks  map[int64]look `json:"looks"`
	Legend []counted      `json:"legend"`
}

type counted struct {
	Key   string `json:"key"`
	Count int    `json:"count"`
	// Devices is of a team that has no rack.
	Devices int `json:"devices,omitempty"`
}

const casesFile = "../../web/src/pages/plan/paint.cases.json"

func readCases(t *testing.T) cases {
	t.Helper()
	raw, err := os.ReadFile(casesFile)
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func paintedBy(paint string, c cases) painted {
	of := statsOf(c.Devices)
	sc := scaleOf(paint, c.Racks, of)
	out := painted{Looks: map[int64]look{}}
	for i := range c.Racks {
		l := lookOf(paint, &c.Racks[i], of[c.Racks[i].ID], c.Roles, sc, c.Heat)
		l.Gauge = math.Round(l.Gauge*1000) / 1000
		// The tone of a number that is not there says nothing.
		if l.Note == "" {
			l.Tone = ""
		}
		l.Mark, l.Tint = "", ""
		out.Looks[c.Racks[i].ID] = l
	}
	for _, r := range legend(paint, out.Looks, c.Devices, c.Roles, langs["en"], c.Heat) {
		out.Legend = append(out.Legend, counted{r.Key, r.count, r.devices})
	}
	return out
}

// Racks are painted by the same on the picture as on the page, which tests itself with the same
// cases.
func TestPaintsAsThePageDoes(t *testing.T) {
	c := readCases(t)
	for _, paint := range Paints {
		if got := paintedBy(paint, c); !reflect.DeepEqual(got, c.Want[paint]) {
			b, _ := json.Marshal(got)
			t.Errorf("%s: got %s", paint, b)
		}
	}
}

// And each device in its rack has the same colour in both.
func TestDevicesHaveThePagesColours(t *testing.T) {
	c := readCases(t)
	names := map[string]string{fine: "fine", badDot: "bad", warnDot: "warn", offDot: "off", tealDot: "teal", asideDot: "aside", bareTint: "bare"}
	for paint, want := range c.Tints {
		for i := range c.Devices {
			if got := names[tintOf(paint, &c.Devices[i], nil, 1, c.Heat)]; got != want[i] {
				t.Errorf("%s: device %d is %s, want %s", paint, c.Devices[i].ID, got, want[i])
			}
		}
	}
}

// A team keeps its colour while others are added, and until there are more teams than colours no two have the same. The page
// has the same cases (paint.test.ts).
func TestTeamsKeepTheirColours(t *testing.T) {
	of := func(ids ...int64) (out []int) {
		teams := make([]model.Team, len(ids))
		for i, id := range ids {
			teams[i].ID = id
		}
		for _, k := range TeamKinds(teams) {
			out = append(out, slices.Index(spare, k.Color))
		}
		return out
	}
	for _, c := range []struct{ ids, want []int64 }{
		{[]int64{2, 1, 3}, []int64{1, 0, 2}},
		{[]int64{5, 2, 4, 1, 3}, []int64{4, 1, 3, 0, 2}},
		{[]int64{1, 6, 11}, []int64{0, 1, 2}},
		{[]int64{1, 2, 3, 4, 5, 6, 7}, []int64{0, 1, 2, 3, 4, 0, 1}},
	} {
		if got := of(c.ids...); fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%v: %v, want %v", c.ids, got, c.want)
		}
	}
}

// The words of the picture are the page's.
func TestWordsAreThePages(t *testing.T) {
	page := ""
	for _, f := range []string{"plan", "common", "health", "clusters", "space", "teams"} {
		raw, err := os.ReadFile("../../web/src/i18n/areas/" + f + ".ts")
		if err != nil {
			t.Fatal(err)
		}
		page += string(raw)
	}
	for _, lang := range Langs {
		if len(langs[lang]) != len(langs["en"]) {
			t.Errorf("%s has %d words, en %d", lang, len(langs[lang]), len(langs["en"]))
		}
		for key, words := range langs[lang] {
			// The page draws this scale, and has no words for it.
			if key == "plan.legend.level.temp" {
				continue
			}
			line, _ := json.Marshal(words)
			if !strings.Contains(page, `"`+key+`": `+string(line)) {
				t.Errorf("%s: the page does not say %s of %s", lang, line, key)
			}
		}
	}
}

func hall() Plan {
	id := func(v int64) *int64 { return &v }
	w := 4200.0
	on := model.Device{DeviceInput: model.DeviceInput{Name: "web", Status: "active", RackID: id(1), HeightU: 2}}
	on.ID, on.Health, on.Observed.PowerState, on.Observed.PowerWatts = 1, "ok", "on", &w
	bad := model.Device{DeviceInput: model.DeviceInput{Name: "db", Status: "failed", RackID: id(2), HeightU: 2}}
	p := Plan{
		Room:    &model.Room{RoomInput: model.RoomInput{Name: `Hall <A> & "B"`, WidthMM: 9000, DepthMM: 6000, TileMM: 600}, SiteName: "본관"},
		Devices: []model.Device{on, bad}, Paint: "health", Lang: "ko", Heat: Heat{32, 40}, At: time.Date(2026, 5, 6, 7, 8, 0, 0, time.UTC),
	}
	for i, name := range []string{"A01", "A02", "A03-with-a-rather-long-name"} {
		r := model.Rack{RackInput: model.RackInput{Name: name, XMM: 600 + int64(i)*600, YMM: 1200, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Rotation: int64(i) * 90}}
		r.ID = int64(i + 1)
		p.Racks = append(p.Racks, r)
	}
	for i, kind := range []string{"cooling", "ups", "door", "column", "wall", "zone", "label", "other", "tile", "tray", "panel", "fan", "sensor", "ramp", "arrow"} {
		p.Objects = append(p.Objects, model.RoomObject{RoomObjectInput: model.RoomObjectInput{Kind: kind, Label: kind + " <1>", XMM: 300 * int64(i), YMM: 3600, WMM: 600, DMM: 900, Rotation: int64(i%4) * 90}})
	}
	return p
}

// read checks that a picture is XML a reader takes, and gives its words.
func read(t *testing.T, svg []byte) string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(string(svg)))
	var words []string
	for {
		tok, err := d.Token()
		if errors.Is(err, io.EOF) {
			return strings.Join(words, "\n")
		}
		if err != nil {
			t.Fatalf("not XML: %v", err)
		}
		if c, ok := tok.(xml.CharData); ok && strings.TrimSpace(string(c)) != "" {
			words = append(words, strings.TrimSpace(string(c)))
		}
	}
}

func TestDraw(t *testing.T) {
	p := hall()
	svg := Draw(p)
	words := read(t, svg)
	for _, want := range []string{`Hall <A> & "B"`, "본관", "9 × 6 m, 타일 600 mm", "2026-05-06", "07:08", "A01", "A03-with-a-rather-long-name", "tray <1>", "진단", "심각", "이상 없음", "장비 없음", "숫자: 이슈 있는 장비 수"} {
		if !strings.Contains(words, want) {
			t.Errorf("the picture does not say %q", want)
		}
	}
	if regexp.MustCompile(`NaN|Inf|="-?\d+e`).Match(svg) {
		t.Error("a number in it is none")
	}
	if strings.Contains(string(svg), "<image") {
		t.Error("a picture under a room that has none")
	}
	// What is reserved is hatched in its rack and said once in the legend; without any, nothing of it is there.
	if strings.Contains(string(svg), "kept") || strings.Contains(words, "예약됨") {
		t.Error("units are reserved in a room that has none")
	}
	p.Kept = []model.RackReservation{{RackReservationInput: model.RackReservationInput{RackID: 1, PositionU: 1, HeightU: 8, FullDepth: true}}, {RackReservationInput: model.RackReservationInput{RackID: 2, PositionU: 40, HeightU: 4, Face: "rear"}}}
	svg = Draw(p)
	if words = read(t, svg); !strings.Contains(words, "예약됨") || !strings.Contains(words, "12 U") || strings.Count(string(svg), `fill="url(#kept)"`) != 3 {
		t.Errorf("%d hatched: %s", strings.Count(string(svg), `fill="url(#kept)"`), words)
	}
	// The sheets left out, with their names.
	p.Hide = []string{"racks", "trays", "words"}
	p.Lang = "en"
	words = read(t, Draw(p))
	for _, gone := range []string{"A01", "tray <1>", "zone <1>", "Health"} {
		if strings.Contains(words, gone) {
			t.Errorf("left out, %q is still there", gone)
		}
	}
	if !strings.Contains(words, "ups <1>") {
		t.Error("what was not left out is gone")
	}
}

// The picture under the plan goes into the file, which then needs nothing beside it.
// The name of a door stands between its leaf and the arc, whichever way it is turned.
func TestDoorName(t *testing.T) {
	where := regexp.MustCompile(`<text x="([0-9.]+)" y="([0-9.]+)"[^>]*>Entrance</text>`)
	leaf := regexp.MustCompile(`A([0-9.]+) `)
	at := func(turn int64) (x, y, r float64) {
		o := model.RoomObject{RoomObjectInput: model.RoomObjectInput{Kind: "door", Label: "Entrance", XMM: 3000, YMM: 2400, WMM: 1200, DMM: 1200, Rotation: turn}}
		svg := string(Draw(Plan{Room: &model.Room{RoomInput: model.RoomInput{Name: "R", WidthMM: 9000, DepthMM: 6000, TileMM: 600}}, Objects: []model.RoomObject{o}}))
		m, a := where.FindStringSubmatch(svg), leaf.FindStringSubmatch(svg)
		if m == nil || a == nil {
			t.Fatalf("turned %d: no name or no arc", turn)
		}
		x, _ = strconv.ParseFloat(m[1], 64)
		y, _ = strconv.ParseFloat(m[2], 64)
		r, _ = strconv.ParseFloat(a[1], 64)
		return x, y - 4, r
	}
	x0, y0, r := at(0)
	x1, y1, _ := at(90)
	x2, y2, _ := at(180)
	x3, y3, _ := at(270)
	// Turned half round it is as far to the other side, and turned a quarter it is no nearer to the middle.
	mx, my := (x0+x2)/2, (y0+y2)/2
	if math.Abs((x1+x3)/2-mx) > 0.2 || math.Abs((y1+y3)/2-my) > 0.2 {
		t.Errorf("not about one middle: %.1f %.1f and %.1f %.1f", mx, my, (x1+x3)/2, (y1+y3)/2)
	}
	half := width("Entrance", 11) / 2
	for turn, p := range map[int][3]float64{0: {x0 - mx + r/2, my + r/2 - y0, 0}, 90: {x1 - mx + r/2, y1 - my + r/2, 90}, 180: {mx + r/2 - x2, y2 - my + r/2, 0}, 270: {mx + r/2 - x3, my + r/2 - y3, 90}} {
		// From the hinge: the near end of the name, and its far corner, which the arc goes round.
		beside, under := 45*r/1200, 0.0
		if p[2] != 0 {
			beside, under = under, beside
		}
		if p[0]-half < beside+2 || p[1]-4.5 < under+2 || math.Hypot(p[0]+half, p[1]+4.5) > r-2 {
			t.Errorf("turned %d: the name is at %.1f %.1f from the hinge, half %.1f long, in an arc of %.1f", turn, p[0], p[1], half, r)
		}
	}
}

// A wall drawn inside the room is open where a door is in it, and whole without one.
func TestDoorOpensAnInnerWall(t *testing.T) {
	put := func(kind string, x, y, w, d, turn int64) model.RoomObject {
		return model.RoomObject{RoomObjectInput: model.RoomObjectInput{Kind: kind, XMM: x, YMM: y, WMM: w, DMM: d, Rotation: turn}}
	}
	count := func(objects ...model.RoomObject) int {
		svg := Draw(Plan{Room: &model.Room{RoomInput: model.RoomInput{Name: "R", WidthMM: 9000, DepthMM: 6000, TileMM: 600}}, Objects: objects})
		return strings.Count(string(svg), `fill="`+paper+`"`)
	}
	level, upright := put("wall", 1000, 3000, 6000, 150, 0), put("wall", 4000, 1000, 150, 4000, 0)
	for _, c := range []struct {
		name string
		in   []model.RoomObject
		more int
	}{
		{"over it", []model.RoomObject{level, put("door", 2000, 2100, 900, 900, 0)}, 1},
		{"under it, drawn first", []model.RoomObject{put("door", 2000, 3150, 900, 900, 180), level}, 1},
		{"beside an upright one", []model.RoomObject{upright, put("door", 4150, 2000, 900, 900, 90)}, 1},
		{"out on the floor", []model.RoomObject{level, put("door", 2000, 1000, 900, 900, 0)}, 0},
		{"past its end", []model.RoomObject{level, put("door", 7500, 2100, 900, 900, 0)}, 0},
	} {
		if got := count(c.in...) - count(); got != c.more {
			t.Errorf("a door %s: %d openings, want %d", c.name, got, c.more)
		}
	}
}

func TestDrawWithPicture(t *testing.T) {
	p := hall()
	p.Room.Picture = &model.RoomPicture{RoomPictureInput: model.RoomPictureInput{XMM: -600, YMM: 0, WidthMM: 4000, Opacity: 40}, Type: "image/png", WPx: 200, HPx: 100}
	p.Picture = []byte("the bytes of it")
	svg := string(Draw(p))
	read(t, []byte(svg))
	if !strings.Contains(svg, `opacity="0.4"`) || !strings.Contains(svg, "data:image/png;base64,dGhlIGJ5dGVzIG9mIGl0") {
		t.Error("the picture is not in the file")
	}
	p.Hide = []string{"picture"}
	if strings.Contains(string(Draw(p)), "<image") {
		t.Error("left out, the picture is still there")
	}
}

// Rooms of any size make a picture of a size that can be opened, and no racks at all is a plan.
func TestDrawSizes(t *testing.T) {
	for _, size := range [][2]int64{{1000, 1000}, {1000, 1000000}, {1000000, 1000000}} {
		svg := Draw(Plan{Room: &model.Room{RoomInput: model.RoomInput{Name: "R", WidthMM: size[0], DepthMM: size[1], TileMM: 100}}, Paint: "fill"})
		read(t, svg)
		m := regexp.MustCompile(`width="([\d.]+)" height="([\d.]+)"`).FindSubmatch(svg)
		if len(m[1]) > 7 || len(m[2]) > 7 || len(svg) > 2<<20 {
			t.Errorf("%v: %s by %s, %d bytes", size, m[1], m[2], len(svg))
		}
	}
	if got := TileName(0) + TileName(25) + TileName(26) + TileName(701) + TileName(702); got != "AZAAZZAAA" {
		t.Errorf("tiles are named %s", got)
	}
	if got := FileName(`서버룸 A/2 "x"`) + " " + FileName("..."); got != "서버룸_a_2_x room" {
		t.Errorf("file names %s", got)
	}
}

// The name of a tray keeps off the racks it hangs over, in the picture as on the page.
func TestClearAlong(t *testing.T) {
	tray, hall := box{0, 0, 400, 20}, box{0, 0, 500, 500}
	for _, c := range []struct {
		run   box
		racks []box
		floor box
		want  float64
		none  bool
	}{
		{run: tray, floor: hall},
		{tray, []box{{0, 0, 300, 60}}, hall, 172, false},
		{tray, []box{{100, 0, 300, 60}}, hall, -172, false},
		// Racks all along it: just past its end, where that is still on the floor.
		{tray, []box{{0, 0, 400, 60}}, hall, 228, false},
		{tray, []box{{0, 0, 400, 60}}, box{0, 0, 400, 500}, 0, true},
		{box{0, 0, 20, 400}, []box{{0, 0, 60, 300}}, hall, 172, false},
	} {
		if got, ok := clearAlong(c.run, 40, 14, c.racks, c.floor); got != c.want || ok == c.none {
			t.Errorf("over %v: %v from the middle, want %v", c.racks, got, c.want)
		}
	}
}

// A temperature is not rounded over a limit it is under. The page has the same cases (paint.test.ts).
func TestDegrees(t *testing.T) {
	for v, want := range map[float64]string{27.4: "27", 27.5: "27.5", 27.96: "27.9", 28: "28", 34.7: "34.7", 35: "35"} {
		if got := degrees(v, Heat{Warm: 28, Hot: 35}); got != want {
			t.Errorf("%v: %s, want %s", v, got, want)
		}
	}
}

// The fans of a cooling unit leave its name free. The page has the same cases (Drawing.test.ts).
func TestFans(t *testing.T) {
	for _, c := range []struct {
		far, near, long float64
		at              []float64
	}{{120, 60, 0, []float64{30, 90}}, {120, 60, 20, []float64{25, 95}}, {20, 10, 0, nil}} {
		at, r := fans(c.far, c.near, c.long)
		if !slices.Equal(at, c.at) || (c.at != nil && (r < 21 || r > 22)) {
			t.Errorf("%v: fans at %v of %v", c, at, r)
		}
	}
}

// The words of a probe stand where there is no rack. The page has the same cases (floor.test.ts).
func TestWordsOfAProbeAreClearOfRacks(t *testing.T) {
	floor, probe := box{0, 0, 600, 400}, box{290, 190, 20, 20}
	right, left := box{320, 0, 40, 400}, box{230, 0, 40, 400}
	for i, c := range []struct {
		of    box
		long  float64
		racks []box
		want  box
	}{
		{probe, 50, nil, box{314, 187, 50, 26}},
		{probe, 50, []box{right}, box{236, 187, 50, 26}},
		{probe, 40, []box{right, left}, box{280, 212, 40, 26}},
		{probe, 40, []box{right, left, {280, 214, 40, 20}}, box{280, 162, 40, 26}},
		{probe, 56, []box{right, left}, box{272, 212, 56, 26}},
		{probe, 90, []box{right, left}, box{314, 187, 90, 26}},
		{box{575, 190, 20, 20}, 50, nil, box{521, 187, 50, 26}},
	} {
		if got := besideOf(c.of, c.long, 26, c.racks, floor); got != c.want {
			t.Errorf("%d: %v, want %v", i, got, c.want)
		}
	}
}
