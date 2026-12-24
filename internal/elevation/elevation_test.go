package elevation

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
)

func at(id int64, name string, pos, h int64, face string, full bool, bays, bay int64) model.Device {
	rack := int64(1)
	d := model.Device{DeviceInput: model.DeviceInput{Name: name, RackID: &rack, PositionU: &pos, HeightU: h, Face: face, FullDepth: full, Bays: bays, Bay: bay, RecordedModel: "EN-4800"}}
	d.ID = id
	return d
}

// No two plates of a face cover each other, whatever the devices share: an overlap is drawn side
// by side, and a device beside the overlap makes room for it.
func TestLayoutCoversNothing(t *testing.T) {
	devices := []model.Device{
		at(1, "wide", 2, 1, "front", true, 1, 1),
		// In the units of the one above on purpose, and a third beside them both.
		at(2, "left", 1, 2, "front", true, 2, 1),
		at(3, "right", 1, 1, "front", true, 2, 2),
		// Four nodes of a chassis, and two that share a node's place.
		at(4, "n1", 10, 2, "front", true, 4, 1), at(5, "n2", 10, 2, "front", true, 4, 2),
		at(6, "n3", 10, 2, "front", true, 4, 3), at(7, "n4", 10, 2, "front", true, 4, 4),
		at(8, "n4b", 11, 1, "front", true, 4, 4),
		at(9, "back", 20, 1, "rear", false, 1, 1),
	}
	for _, face := range []string{"front", "rear"} {
		plates := layout(42, devices, face)
		for i, a := range plates {
			if a.x < 0 || a.x+a.w > 1+1e-9 || a.w <= 0 {
				t.Errorf("%s: %s is at %v, %v wide", face, a.d.Name, a.x, a.w)
			}
			for _, b := range plates[i+1:] {
				if a.bottom <= b.top && b.bottom <= a.top && a.x < b.x+b.w-1e-9 && b.x < a.x+a.w-1e-9 {
					t.Errorf("%s: %s is drawn over %s", face, a.d.Name, b.d.Name)
				}
			}
		}
	}
	find := func(face, name string) plate {
		for _, p := range layout(42, devices, face) {
			if p.d.Name == name {
				return p
			}
		}
		t.Fatalf("%s is not drawn on the %s", name, face)
		return plate{}
	}
	// The nodes are in no one's way, the first on the left of the front and the right of the rear.
	if p := find("front", "n1"); p.overlap || p.x != 0 || p.w != 0.25 {
		t.Errorf("n1 on the front: %+v", p)
	}
	if p := find("rear", "n1"); p.mounted || p.x != 0.75 {
		t.Errorf("n1 on the rear: %+v", p)
	}
	if !find("front", "n4").overlap || !find("front", "n4b").overlap || find("front", "n3").overlap {
		t.Error("the overlap is not marked on the two that share a place")
	}
}

// What stands along the rack is where the page has it: both go by the same cases.
func TestStandingIsAsOnThePage(t *testing.T) {
	b, err := os.ReadFile("../../web/src/lib/standing.cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		What    string
		Devices []struct {
			ID        int64
			Name      string
			HeightU   int64  `json:"height_u"`
			StandSide string `json:"stand_side"`
		}
		Want []string
	}
	if err := json.Unmarshal(b, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, c := range cases {
		var devices []model.Device
		for _, d := range c.Devices {
			one := at(d.ID, d.Name, 1, d.HeightU, "front", true, 1, 1)
			one.StandSide = d.StandSide
			devices = append(devices, one)
		}
		var got []string
		for _, s := range standing(devices) {
			got = append(got, fmt.Sprintf("%d %s %d/%d", s.d.ID, map[bool]string{false: "left", true: "right"}[s.right], s.part+1, s.of))
		}
		if !slices.Equal(got, c.Want) {
			t.Errorf("%s: %v, want %v", c.What, got, c.Want)
		}
	}
	// They are drawn on the rear, up their length, and the units are narrower for them there alone.
	r := &model.Rack{RackInput: model.RackInput{Name: "A01", HeightU: 42}}
	pdu := at(1, "pdu-a", 1, 0, "front", true, 1, 1)
	pdu.PositionU = nil
	rear, front := string(SVG(r, []model.Device{pdu}, Options{Face: "rear"})), string(SVG(r, []model.Device{pdu}, Options{Face: "front"}))
	if !strings.Contains(rear, "rotate(-90") || !strings.Contains(rear, `width="302" height="840" fill="#f3f4f6"`) {
		t.Errorf("the rear: %s", rear)
	}
	if strings.Contains(front, "rotate(-90") || !strings.Contains(front, `width="320" height="840" fill="#f3f4f6"`) {
		t.Errorf("the front: %s", front)
	}
}

// The drawing is XML a reader takes, whatever the names are, and says what is in no unit.
func TestSVGIsWellFormed(t *testing.T) {
	r := &model.Rack{RackInput: model.RackInput{Name: `A<01> & "B"`, HeightU: 42}, RoomName: "서버룸 1", UsedU: 4}
	pdu := at(3, "pdu-a01-a", 1, 0, "rear", false, 1, 1)
	pdu.PositionU = nil
	devices := []model.Device{at(1, "web<script>\x01", 1, 1, "front", true, 1, 1), at(2, strings.Repeat("긴 이름 ", 30), 5, 3, "front", true, 3, 2), pdu}
	for _, o := range []Options{{Face: "both", Lang: "ko"}, {Face: "rear", Lang: "en"}} {
		b := SVG(r, devices, o)
		dec := xml.NewDecoder(strings.NewReader(string(b)))
		for {
			_, err := dec.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
		}
		if !strings.Contains(string(b), "pdu-a01-a") || strings.Contains(string(b), "<script") {
			t.Errorf("%s", b)
		}
	}
	if s := string(SVG(r, devices, Options{NoName: true})); strings.Contains(s, "A&lt;01&gt;") || !strings.Contains(s, "Front") {
		t.Errorf("without its name: %s", s)
	}
	// What is reserved is on the faces that it holds, with what it is for.
	kept := []model.RackReservation{{RackReservationInput: model.RackReservationInput{Name: "Order <1182>", PositionU: 20, HeightU: 4, Face: "front"}}, {RackReservationInput: model.RackReservationInput{Name: "deep", PositionU: 30, HeightU: 2, FullDepth: true}}}
	s := string(SVG(r, devices, Options{Lang: "en", Kept: kept}))
	if strings.Count(s, "Reserved: Order &lt;1182&gt;") != 1 || strings.Count(s, "Reserved: deep") != 2 || strings.Count(s, "url(#kept)") != 3 {
		t.Errorf("%s", s)
	}
	if s := string(SVG(r, devices, Options{Lang: "ko"})); !strings.Contains(s, "42U 중 4U 사용") || !strings.Contains(s, "뒷면") {
		t.Errorf("%s", s)
	}
}
