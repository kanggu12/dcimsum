package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// rackOf adds a rack of a room.
func rackOf(t *testing.T, s *Store, room int64, name string, high int64, change func(in *model.RackInput)) int64 {
	t.Helper()
	in := model.RackInput{RoomID: room, Name: name, WidthMM: 600, DepthMM: 1200, HeightU: high, Status: "active", Tags: model.Tags{}}
	if change != nil {
		change(&in)
	}
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateRack(context.Background(), tx, &in); return })
	return id
}

// find looks for a place.
func find(t *testing.T, s *Store, q SpaceQuery) *model.SpaceAnswer {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 50
	}
	v, err := s.FindSpace(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// fitted writes the racks of an answer with the units of each: A01:1-4,9 A02:1.
func fitted(v *model.SpaceAnswer) []string {
	out := []string{}
	for _, r := range v.Racks {
		at := r.RackName + ":"
		for i, g := range r.Runs {
			if i > 0 {
				at += ","
			}
			at += fmt.Sprintf("%d-%d", g.PositionU, g.PositionU+g.HeightU-1)
		}
		out = append(out, at)
	}
	return out
}

// whyNot are the reasons of each rack that does not take them.
func whyNot(v *model.SpaceAnswer) map[string][]string {
	out := map[string][]string{}
	for _, r := range v.Refused {
		for _, w := range r.Reasons {
			out[r.RackName] = append(out[r.RackName], w.Code)
		}
	}
	return out
}

// Devices go into the smallest gap that takes all of them, from its lowest unit; into several where none does; and
// not into units that a device takes on a face they need, that devices share side by side, that are reserved, or that
// a work order will fill.
func TestSpaceUnits(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		r, err := s.GetRack(ctx, tx, rack)
		if err != nil {
			return err
		}
		r.HeightU = 20
		return s.UpdateRack(ctx, tx, rack, r.Version, &r.RackInput)
	})
	// Free: 1-6, 9-10 and 12-20.
	mount(t, s, rack, "two-high", 7, 2, 1, 1)
	mount(t, s, rack, "node1", 11, 1, 4, 1)
	for _, c := range []struct {
		name string
		q    SpaceQuery
		want []string
	}{
		{"one fits the small gap", SpaceQuery{Count: 1, HeightU: 2}, []string{"A01:9-10"}},
		{"three of two units fit the middle one", SpaceQuery{Count: 3, HeightU: 2}, []string{"A01:1-6"}},
		{"four go into the large one", SpaceQuery{Count: 4, HeightU: 2}, []string{"A01:12-19"}},
		{"six into the two largest", SpaceQuery{Count: 6, HeightU: 2}, []string{"A01:1-4,12-19"}},
		{"eight into all of them", SpaceQuery{Count: 8, HeightU: 2}, []string{"A01:1-6,9-10,12-19"}},
		{"nine are one too many", SpaceQuery{Count: 9, HeightU: 2}, []string{}},
		{"nodes side by side share their units", SpaceQuery{Count: 7, HeightU: 2, Bays: 4}, []string{"A01:1-4"}},
	} {
		if got := fitted(find(t, s, c.q)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	v := find(t, s, SpaceQuery{Count: 7, HeightU: 2, Bays: 4})
	if p := v.Racks[0].Places; len(p) != 7 || p[0] != (model.SpacePlace{PositionU: 1, HeightU: 2, Bay: 1, Bays: 4}) || p[4] != (model.SpacePlace{PositionU: 3, HeightU: 2, Bay: 1, Bays: 4}) || p[6].Bay != 3 {
		t.Errorf("%+v", p)
	}
	if u := v.Racks[0].Units; u.Now != 3 || u.Adds != 4 || u.After != 7 || *u.Left != 13 {
		t.Errorf("%+v", u)
	}

	// Behind a shallow device there is room for another one, which takes no unit that was free.
	d := at(rack, "shallow", 1, 6)
	d.FullDepth = false
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &d, false); return err })
	v = find(t, s, SpaceQuery{Count: 1, HeightU: 5, Shallow: true, Face: "rear"})
	if got := fitted(v); !slices.Equal(got, []string{"A01:1-5"}) || v.Racks[0].Units.Adds != 0 {
		t.Errorf("behind it: %v %+v", got, v.Racks)
	}
	if got := fitted(find(t, s, SpaceQuery{Count: 1, HeightU: 5, Shallow: true})); !slices.Equal(got, []string{"A01:12-16"}) {
		t.Errorf("before it: %v", got)
	}

	// What is reserved and what a work order puts in are taken, though no device is there.
	_, mina := person(t, s, "Mina")
	id := reserve(t, mina, s, hold(rack, "Batch", 12, 4, 0, 0))
	write(t, s, func(tx *sql.Tx) error {
		order, err := s.CreateWorkOrder(ctx, tx, &model.WorkOrderInput{Title: "Install", Kind: "install", State: "draft"}, "olive")
		if err != nil {
			return err
		}
		in := at(rack, "new", 17, 1)
		_, err = s.AddWorkStep(ctx, tx, order, &model.WorkStepInput{Kind: "install", Device: &in})
		return err
	})
	v = find(t, s, SpaceQuery{Count: 1, HeightU: 3})
	if got := fitted(v); !slices.Equal(got, []string{"A01:18-20"}) || v.Racks[0].Units.Held != 5 {
		t.Errorf("beside what is to come: %v %+v", got, v.Racks)
	}
	// Whose the units are that are neither a device's nor reserved.
	if p := v.Racks[0].Planned; len(p) != 1 || p[0].WorkOrder != "Install" || p[0].Name != "new" || p[0].PositionU != 17 || p[0].HeightU != 1 || !p[0].FullDepth {
		t.Errorf("planned: %+v", p)
	}
	if got := fitted(find(t, s, SpaceQuery{Count: 1, HeightU: 4})); len(got) != 0 {
		t.Errorf("four units are not free: %v", got)
	}
	// Looked for the reservation itself, its own units are free.
	if got := fitted(find(t, s, SpaceQuery{Count: 1, HeightU: 4, Without: []int64{id}})); !slices.Equal(got, []string{"A01:12-15"}) {
		t.Errorf("without the reservation: %v", got)
	}
	// Another rack is taken when it is asked for alone.
	other := rackOf(t, s, room, "B01", 10, nil)
	if got := fitted(find(t, s, SpaceQuery{Count: 1, HeightU: 4, RackID: other})); !slices.Equal(got, []string{"B01:1-4"}) {
		t.Errorf("one rack: %v", got)
	}
}

// A rack is left out with the reason: no units, over its weight or its budget with what is still to come in it, too
// warm, or out of use. Of those that take them, the one with the most left of its tightest limit is first.
func TestSpaceLimitsAndOrder(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, a1 := fixture(t, s)
	watts := func(w int64) func(in *model.RackInput) {
		return func(in *model.RackInput) { in.PowerBudgetW, in.MaxWeightKG = &w, ptr(200.0) }
	}
	roomy, near, over := rackOf(t, s, room, "roomy", 42, watts(10000)), rackOf(t, s, room, "near", 42, watts(3000)), rackOf(t, s, room, "over", 42, watts(2400))
	rackOf(t, s, room, "full", 3, watts(10000))
	heavy, broken, warm := rackOf(t, s, room, "heavy", 42, watts(10000)), rackOf(t, s, room, "broken", 42, watts(10000)), rackOf(t, s, room, "warm", 42, watts(10000))
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE racks SET status = 'failed' WHERE id = ?", broken)
		return err
	})
	on := map[int64]float64{}
	for _, r := range []int64{near, over, warm} {
		on[mount(t, s, r, "in-"+itoa(int(r)), 1, 1, 1, 1)] = 500
	}
	draws(t, s, on)
	d := at(heavy, "heavy-one", 1, 1)
	d.WeightKG = ptr(170.0)
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateDevice(ctx, tx, &d, false)
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE device_now SET inlet_temp = 33 WHERE device_id = (SELECT id FROM devices WHERE rack_id = ?)", warm)
		return err
	})
	q := SpaceQuery{Count: 2, HeightU: 2, PowerW: 1000, WeightKG: 20, Cool: true}
	v := find(t, s, q)
	// The one without limits on record comes last: it is not known whether it holds.
	if got := fitted(v); !slices.Equal(got, []string{"roomy:1-4", "near:2-5", "A01:1-4"}) || v.Total != 3 {
		t.Errorf("%v", got)
	}
	if r := v.Racks[0]; r.Tightest != (model.SpaceTight{What: "power", LeftPct: 80}) || r.Power.After != 2000 || *r.Power.Left != 8000 || r.Weight.After != 40 || r.Holds != nil {
		t.Errorf("%+v", r)
	}
	if r := v.Racks[1]; r.Tightest != (model.SpaceTight{What: "power", LeftPct: 16}) {
		t.Errorf("%+v", r.Tightest)
	}
	no := whyNot(v)
	for name, want := range map[string]string{"over": "power", "heavy": "weight", "full": "no_units", "broken": "status", "warm": "warm"} {
		if got := no[name]; len(got) != 1 || got[0] != want {
			t.Errorf("%s: %v, want %s", name, got, want)
		}
	}
	for _, r := range v.Refused {
		if want := map[string]int64{"over": 1, "heavy": 1, "full": 1}[r.RackName]; r.Takes != want {
			t.Errorf("%s takes %d, want %d", r.RackName, r.Takes, want)
		}
		if r.RackName == "over" && (r.Reasons[0].What != "rack" || *r.Reasons[0].Need != 2000 || *r.Reasons[0].Left != 1900) {
			t.Errorf("%+v", r.Reasons[0])
		}
	}
	if len(v.Reasons) != 5 {
		t.Errorf("%+v", v.Reasons)
	}
	// Not asked to be cool, the warm one comes after those that are.
	q.Cool = false
	if got := fitted(find(t, s, q)); !slices.Equal(got, []string{"roomy:1-4", "near:2-5", "A01:1-4", "warm:2-5"}) {
		t.Errorf("with the warm one: %v", got)
	}
	// What is reserved counts toward the power and the weight that are left.
	_, mina := person(t, s, "Mina")
	in := hold(roomy, "Batch", 1, 8, 4, 2)
	in.PowerW, in.WeightKG = ptr(int64(8100)), ptr(100.0)
	reserve(t, mina, s, in)
	v = find(t, s, SpaceQuery{Count: 2, HeightU: 2, PowerW: 1000, WeightKG: 20, RackID: roomy})
	if no := whyNot(v)["roomy"]; !slices.Equal(no, []string{"power"}) {
		t.Errorf("%v %+v", no, v)
	}
	if v = find(t, s, SpaceQuery{Count: 1, HeightU: 2, PowerW: 1000, WeightKG: 20, RackID: roomy}); len(v.Racks) != 1 || v.Racks[0].Power.Held != 8100 || v.Racks[0].Weight.Held != 100 {
		t.Errorf("%+v", v)
	}
	// A planned device that says nothing is taken to draw what another one of its model does.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET recorded_model = 'EX-1' WHERE rack_id = ?", near)
		if err != nil {
			return err
		}
		p := at(a1, "coming", 1, 1)
		p.Status, p.RecordedModel = "planned", "ex-1"
		_, err = s.CreateDevice(ctx, tx, &p, false)
		return err
	})
	if v = find(t, s, SpaceQuery{Count: 1, HeightU: 1, PowerW: 10, RackID: a1}); v.Racks[0].Power.Held != 500 || v.Racks[0].Power.Unknown != 0 || v.Racks[0].Weight.Unknown != 1 {
		t.Errorf("%+v", v.Racks[0].Power)
	}
}

// Each part of the chain of power that a rack hangs on says what it carries with the devices, and with the other side
// gone; a rack whose circuits would be over then comes after one whose hold, and one over them as it is takes none.
func TestSpaceFeeds(t *testing.T) {
	s := open(t)
	f := newChainFixture(t, s)
	bare := rackOf(t, s, f.room, "bare", 42, nil)
	// A carries 500 + 500 + 600 and B 500 + 500 + 400 of 3680 W; without A, B carries 2400.
	feed := func(v *model.SpaceAnswer, name string) model.SpaceFeed {
		t.Helper()
		for _, r := range v.Racks {
			for _, p := range r.Feeds {
				if p.Name == name {
					return p
				}
			}
		}
		t.Fatalf("no %s in %+v", name, v)
		return model.SpaceFeed{}
	}
	v := find(t, s, SpaceQuery{Count: 2, HeightU: 1, PowerW: 500, RackID: f.rack})
	b := feed(v, "B-1")
	if b.Level != "circuit" || b.Panel != "PP-B" || b.Side != "B" || b.RatedW != 3680 || b.NowW != 1400 || b.AfterW != 1900 || b.FailsW != 3400 || !b.Holds || b.IfFails == nil || b.IfFails.Name != "UPS-A" && b.IfFails.Name != "pdu-a" && b.IfFails.Name != "PP-A" && b.IfFails.Name != "A-1" {
		t.Errorf("%+v", b)
	}
	// A carries 3600 without B; the circuit is named, and not the PDU on it that carries the same.
	if r := v.Racks[0]; r.Holds == nil || !*r.Holds || r.OneFeed || r.Tightest != (model.SpaceTight{What: "feed", Name: "A-1", LeftPct: 2}) {
		t.Errorf("%+v", r)
	}
	// 1500 W more are too much for B alone, and not while both sides are there.
	v = find(t, s, SpaceQuery{Count: 3, HeightU: 1, PowerW: 500, RackID: f.rack})
	if b = feed(v, "B-1"); b.FailsW != 3900 || b.Holds || *v.Racks[0].Holds {
		t.Errorf("%+v", b)
	}
	// Both are over then, and the one that is over the most is named.
	if r := v.Racks[0]; r.Tightest != (model.SpaceTight{What: "feed", Name: "A-1"}) {
		t.Errorf("%+v", r.Tightest)
	}
	// 5000 W more are too much for each side as it is.
	v = find(t, s, SpaceQuery{Count: 5, HeightU: 1, PowerW: 1000, RackID: f.rack})
	if len(v.Racks) != 0 || len(v.Refused) != 1 || v.Refused[0].Reasons[0].Code != "power" || !slices.Contains([]string{"pdu", "circuit"}, v.Refused[0].Reasons[0].What) || v.Refused[0].Takes != 4 {
		t.Errorf("%+v", v.Refused)
	}
	// A rack of which nothing is known comes between one that holds and one that does not.
	order := func(count int64, watts float64) []string {
		var out []string
		for _, r := range find(t, s, SpaceQuery{Count: count, HeightU: 1, PowerW: watts}).Racks {
			out = append(out, r.RackName)
		}
		return out
	}
	if got := order(2, 500); !slices.Equal(got, []string{"A01", "bare"}) {
		t.Errorf("%v", got)
	}
	if got := order(3, 500); !slices.Equal(got, []string{"bare", "A01"}) {
		t.Errorf("%v", got)
	}
	// What is reserved in the rack is on its circuits as well.
	_, mina := person(t, s, "Mina")
	in := hold(f.rack, "Batch", 20, 2, 0, 0)
	in.PowerW = ptr(int64(1000))
	id := reserve(t, mina, s, in)
	if b = feed(find(t, s, SpaceQuery{Count: 1, HeightU: 1, PowerW: 500, RackID: f.rack}), "B-1"); b.NowW != 1900 || b.FailsW != 3900 || b.Holds {
		t.Errorf("%+v", b)
	}
	if b = feed(find(t, s, SpaceQuery{Count: 1, HeightU: 1, PowerW: 500, RackID: f.rack, Without: []int64{id}}), "B-1"); b.NowW != 1400 {
		t.Errorf("%+v", b)
	}
	// One PDU is one feed: such a rack is last, and left out when two are asked for.
	d := device("pdu-c")
	d.Kind, d.RackID, d.HeightU = "pdu", &bare, 0
	write(t, s, func(tx *sql.Tx) error { _, err := s.CreateDevice(context.Background(), tx, &d, false); return err })
	v = find(t, s, SpaceQuery{Count: 1, HeightU: 1, RackID: bare})
	if r := v.Racks[0]; !r.OneFeed || r.Holds == nil || *r.Holds {
		t.Errorf("%+v", r)
	}
	if no := whyNot(find(t, s, SpaceQuery{Count: 1, HeightU: 1, TwoFeeds: true})); !slices.Equal(no["bare"], []string{"one_feed"}) || no["A01"] != nil {
		t.Errorf("%v", no)
	}
}

// Spread, the devices go into as few racks as it takes, all of one room unless any will do, and no more into one than
// was said; those without a place are counted.
func TestSpaceSpread(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, _ := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM racks"); return err })
	var hall int64
	write(t, s, func(tx *sql.Tx) (err error) {
		hall, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 12000, DepthMM: 9000, TileMM: 600})
		return err
	})
	small := func(n int64) func(in *model.RackInput) {
		return func(in *model.RackInput) { in.PowerBudgetW = &n }
	}
	rackOf(t, s, room, "A01", 10, small(3000))
	rackOf(t, s, room, "A02", 10, small(5000))
	rackOf(t, s, room, "A03", 10, small(2000))
	rackOf(t, s, hall, "B01", 20, small(9000))
	in := func(v *model.SpaceAnswer) []string {
		out := []string{}
		for _, r := range v.Racks {
			out = append(out, fmt.Sprintf("%s %d", r.RackName, r.Devices))
		}
		return out
	}
	for _, c := range []struct {
		name    string
		q       SpaceQuery
		want    []string
		missing int64
	}{
		{"one rack that takes all of them is enough", SpaceQuery{Count: 8, PowerW: 1000}, []string{"B01 8"}, 0},
		{"in a room, those that take the most", SpaceQuery{Count: 7, PowerW: 1000, RoomID: room}, []string{"A01 2", "A02 5"}, 0},
		{"at most two in one", SpaceQuery{Count: 5, PowerW: 1000, PerRack: 2}, []string{"A01 2", "A02 2", "A03 1"}, 0},
		{"over the rooms", SpaceQuery{Count: 14, PowerW: 1000, AnyRoom: true}, []string{"A02 5", "B01 9"}, 0},
		{"more than there is room for", SpaceQuery{Count: 11, PowerW: 1000, RoomID: room}, []string{"A01 3", "A02 5", "A03 2"}, 1},
	} {
		c.q.HeightU, c.q.Spread = 1, true
		v := find(t, s, c.q)
		if got := in(v); !slices.Equal(got, c.want) || v.Missing != c.missing {
			t.Errorf("%s: %v and %d without a place, want %v and %d", c.name, got, v.Missing, c.want, c.missing)
		}
	}
}

// What a model draws at most is read from the hours of its devices, and is what a wish for it goes by, with its height
// and its weight; devices on record are looked for as they are.
func TestSpaceOfAModel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	like := func(name string, unit int64) int64 {
		in := at(rack, name, unit, 2)
		in.RecordedManufacturer, in.RecordedModel, in.WeightKG = "Example", "EX-2200", ptr(25.0)
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
		return id
	}
	a, b := like("a", 1), like("b", 3)
	if d, err := s.ModelDraw(ctx, s.Read(), "Example", "EX-2200"); err != nil || d != nil {
		t.Fatalf("nothing was measured: %+v %v", d, err)
	}
	draws(t, s, map[int64]float64{a: 400, b: 450})
	hour := int64(model.Now()) / hourMS
	say := func(id, hours int64, watts float64) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			at := model.Millis((hour - hours) * hourMS)
			return s.AddSamples(ctx, tx, id, "bmc", at, []metrics.Reading{{Series: metrics.Series{Metric: "power.draw"}, Value: watts}, {Series: metrics.Series{Metric: "temp.inlet"}, Value: 9999}})
		})
	}
	say(a, 200, 812)
	say(b, 100, 640)
	// Longer ago than it looks back.
	say(b, 31*24, 2000)
	for more := true; more; {
		var err error
		if more, err = s.RollPeaks(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	d, err := s.ModelDraw(ctx, s.Read(), "", "ex-2200")
	if err != nil || d == nil || d.Watts != 812 || d.DeviceName != "a" || d.Devices != 2 || d.Days != 30 || d.From != model.FromMeasured || d.Manufacturer != "Example" || d.Model != "EX-2200" {
		t.Fatalf("%+v %v", d, err)
	}
	v := find(t, s, SpaceQuery{Count: 2, Model: "ex-2200"})
	if w := v.Wish; w.HeightU != 2 || *w.PowerW != 812 || *w.WeightKG != 25 || w.PowerFrom == nil || w.Manufacturer != "Example" || v.Racks[0].Power.Adds != 1624 {
		t.Errorf("%+v", v.Wish)
	}
	// Of a model that nobody has here the library says how high it is, what it weighs and what it may draw.
	lib, err := s.ModelFacts(ctx, s.Read(), "Dell", "PowerEdge R640")
	if err != nil || lib.HeightU == nil || lib.MaxWatts == nil {
		t.Fatalf("%+v %v", lib, err)
	}
	if w := find(t, s, SpaceQuery{Count: 1, Manufacturer: "Dell", Model: "PowerEdge R640"}).Wish; w.HeightU != *lib.HeightU || w.PowerFrom == nil || w.PowerFrom.From != model.FromLibrary || *w.PowerW != float64(*lib.MaxWatts) {
		t.Errorf("%+v %+v", w, w.PowerFrom)
	}
	// What is said is not filled in.
	if w := find(t, s, SpaceQuery{Count: 2, Model: "EX-2200", PowerW: 700, HeightU: 1, WeightKG: 20}).Wish; w.HeightU != 1 || *w.PowerW != 700 || *w.WeightKG != 20 || w.PowerFrom != nil {
		t.Errorf("%+v", w)
	}

	loose := func(name string, high int64) int64 {
		in := device(name)
		in.HeightU, in.RecordedManufacturer, in.RecordedModel = high, "Example", "EX-2200"
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
		return id
	}
	one, four := loose("one", 1), loose("four", 4)
	v = find(t, s, SpaceQuery{Devices: []int64{one, four}})
	if len(v.Racks) != 1 || v.Wish.Count != 2 || v.Wish.HeightU != 0 {
		t.Fatalf("%+v", v)
	}
	// The tall one stands at the bottom, and each says which it is.
	if p := v.Racks[0].Places; len(p) != 2 || p[0].Name != "four" || p[0].PositionU != 5 || p[0].DeviceID != four || p[1].Name != "one" || p[1].PositionU != 9 || p[1].HeightU != 1 {
		t.Errorf("%+v", p)
	}
	if v.Racks[0].Power.Adds != 1624 {
		t.Errorf("%+v", v.Racks[0].Power)
	}
}

// Racks that hang on one panel share what it can give: what was put into the first counts when the second is filled, and
// each of them says what the panel carries with all of them in.
func TestSpreadOverOnePanel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM racks"); return err })
	volts, amps := int64(230), int64(10)
	var panels [2]int64
	write(t, s, func(tx *sql.Tx) (err error) {
		for i, side := range []string{"A", "B"} {
			if panels[i], err = s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, Name: "PP-" + side, Volts: &volts, Amps: &amps, Phases: 1}); err != nil {
				return err
			}
		}
		return nil
	})
	for _, name := range []string{"A01", "A02"} {
		rack := rackOf(t, s, room, name, 42, nil)
		for i, side := range []string{"a", "b"} {
			d := device("pdu-" + name + side)
			d.Kind, d.RackID, d.HeightU = "pdu", &rack, 0
			write(t, s, func(tx *sql.Tx) error {
				circuit, err := s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: panels[i], Name: name + side, Volts: 230, Amps: 32, Phases: 1})
				if err != nil {
					return err
				}
				id, err := s.CreateDevice(ctx, tx, &d, false)
				if err != nil {
					return err
				}
				return s.SetPDUCircuit(ctx, tx, id, &circuit)
			})
		}
	}
	at := func(count int64) (*model.SpaceAnswer, []string) {
		v := find(t, s, SpaceQuery{Count: count, HeightU: 1, PowerW: 1000, Spread: true})
		var out []string
		for _, r := range v.Racks {
			fails := 0.0
			for _, p := range r.Feeds {
				if p.Name == "PP-A" {
					fails = p.FailsW
				}
			}
			out = append(out, fmt.Sprintf("%s %d %t %.0f", r.RackName, r.Devices, *r.Holds, fails))
		}
		return v, out
	}
	// One panel alone carries two of them, and no third.
	if _, got := at(2); !slices.Equal(got, []string{"A01 2 true 2000"}) {
		t.Errorf("%v", got)
	}
	// Four go in, in two racks, and neither holds then, the first as little as the second.
	if v, got := at(4); !slices.Equal(got, []string{"A01 2 false 4000", "A02 2 false 4000"}) || v.Missing != 0 {
		t.Errorf("%v", got)
	}
	// 2300 W on each side are four of them, whatever the racks have room for.
	if v, got := at(6); v.Missing != 2 {
		t.Errorf("%v, %d without a place", got, v.Missing)
	}
}

// TestSpaceOfOneThatIsThere: a device takes along what it draws from the rack it is in.
func TestSpaceOfOneThatIsThere(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	rack := rackOf(t, s, room, "R1", 42, func(in *model.RackInput) { in.PowerBudgetW, in.MaxWeightKG = ptr(int64(1000)), ptr(100.0) })
	in := at(rack, "big", 1, 2)
	in.WeightKG = ptr(60.0)
	in.BMCProtocol, in.BMCAddress, in.CollectEnabled = "redfish", ptr("198.51.100.9"), true
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(AsSystem(ctx, "test"), tx, &in, false); return })
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, "redfish", "status", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, id, "redfish", &Observation{Facts: map[string]any{"bmc.power_state": "on", "bmc.power_watts": 800.0}, Partial: true}, "ok", "", "", 10)
	})
	v := find(t, s, SpaceQuery{Devices: []int64{id}, RackID: rack})
	for _, r := range v.Racks {
		if r.Power.Now != 0 || r.Power.After != 800 || r.Weight.After != 60 {
			t.Errorf("weight %+v, power %+v", r.Weight, r.Power)
		}
	}
	for _, r := range v.Refused {
		for _, w := range r.Reasons {
			t.Errorf("its own rack is refused: %s %s, needs %v of %v", w.Code, w.What, *w.Need, *w.Left)
		}
	}
}

// TestSpaceOnItsOwnCircuits: nor do its circuits carry any more once it is in other units of its rack.
func TestSpaceOnItsOwnCircuits(t *testing.T) {
	s := open(t)
	f := newChainFixture(t, s)
	// Of the 1,600 W on the one side and the 1,400 W on the other 500 are its own on each.
	want := map[string][2]float64{"pdu-a": {1100, 1600}, "pdu-b": {900, 1400}, "A-1": {1100, 1600}, "B-1": {900, 1400}, "UPS-A": {1100, 1600}, "UPS-B": {900, 1400}}
	v := find(t, s, SpaceQuery{Devices: []int64{f.both1}, RackID: f.rack})
	seen := 0
	for _, r := range v.Racks {
		for _, p := range r.Feeds {
			if w, ok := want[p.Name]; ok {
				if seen++; p.NowW != w[0] || p.AfterW != w[1] {
					t.Errorf("%s %s: %.0f W and then %.0f W, want %v", p.Level, p.Name, p.NowW, p.AfterW, w)
				}
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%d of its parts are there, want %d", seen, len(want))
	}
}

// TestSpaceRacksAsTheyAre: a rack that is over a limit already takes nothing, whatever was said of the devices, and one
// that is only planned comes after those that stand there.
func TestSpaceRacksAsTheyAre(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	over := rackOf(t, s, room, "over", 42, func(in *model.RackInput) { in.PowerBudgetW, in.MaxWeightKG = ptr(int64(500)), ptr(50.0) })
	rackOf(t, s, room, "planned", 47, func(in *model.RackInput) { in.Status = "planned" })
	in := at(over, "big", 1, 2)
	in.WeightKG = ptr(60.0)
	in.BMCProtocol, in.BMCAddress, in.CollectEnabled = "redfish", ptr("198.51.100.9"), true
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(AsSystem(ctx, "test"), tx, &in, false); return })
	write(t, s, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, id, "redfish", "status", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, id, "redfish", &Observation{Facts: map[string]any{"bmc.power_state": "on", "bmc.power_watts": 800.0}, Partial: true}, "ok", "", "", 10)
	})
	v := find(t, s, SpaceQuery{Count: 1, HeightU: 1, Limit: 50})
	var names []string
	for _, r := range v.Racks {
		names = append(names, r.RackName)
	}
	if len(names) == 0 || names[len(names)-1] != "planned" || slices.Contains(names, "over") {
		t.Errorf("found, in this order: %v", names)
	}
	for _, r := range v.Refused {
		if r.RackName != "over" {
			continue
		}
		got := map[string]float64{}
		for _, w := range r.Reasons {
			if w.Need == nil && w.Left != nil {
				got[w.Code] = *w.Left
			}
		}
		if got["weight"] != -10 || got["power"] != -300 || r.Takes != 0 {
			t.Errorf("why not: %v, takes %d", got, r.Takes)
		}
		return
	}
	t.Error("the rack that is over its limits is not among those that take nothing")
}

// TestSpaceWeightOfTheModel: a device without a weight on record weighs what its model does, and one that nobody knows
// it of is counted as unknown.
func TestSpaceWeightOfTheModel(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, _ := fixture(t, s)
	rack := rackOf(t, s, room, "R9", 42, func(in *model.RackInput) { in.MaxWeightKG = ptr(100.0) })
	write(t, s, func(tx *sql.Tx) error {
		m := model.DeviceModelInput{Manufacturer: "Example", Model: "EX-1"}
		m.WeightKG, m.PowerInlets = ptr(28.6), ptr(int64(2))
		_, err := s.CreateStoredModel(ctx, tx, &m)
		return err
	})
	add := func(name, of string) (id int64) {
		in := device(name)
		in.RecordedManufacturer, in.RecordedModel, in.HeightU = "Example", of, 1
		write(t, s, func(tx *sql.Tx) (err error) { id, err = s.CreateDevice(ctx, tx, &in, false); return })
		return id
	}
	known, unknown := add("a", "EX-1"), add("b", "EX-9")
	v := find(t, s, SpaceQuery{Devices: []int64{known, unknown}, RackID: rack})
	if len(v.Racks) != 1 || v.Racks[0].Weight.Adds != 28.6 || v.Racks[0].Weight.Unknown != 1 {
		t.Errorf("%+v", v.Racks)
	}
	if v = find(t, s, SpaceQuery{Count: 1, Manufacturer: "Example", Model: "EX-1", RackID: rack}); v.Wish.PowerInlets == nil || *v.Wish.PowerInlets != 2 {
		t.Errorf("its inlets: %+v", v.Wish)
	}
}

// TestSpaceOfOneMeasuredAtItsOutlets: a switch without a BMC is known by its outlets alone.
func TestSpaceOfOneMeasuredAtItsOutlets(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE device_now SET power_watts = NULL, power_from = '', power_ok = 0, power_seen_at = NULL"); err != nil {
			return err
		}
		r, err := s.GetRack(ctx, tx, f.rack)
		if err != nil {
			return err
		}
		r.PowerBudgetW = ptr(int64(1500))
		return s.UpdateRack(ctx, tx, f.rack, r.Version, &r.RackInput)
	})
	outlet := func(n string, w float64) map[string]any {
		return map[string]any{"outlet": n, "state": "on", "power_watts": w}
	}
	for _, p := range []int64{f.pduA, f.pduB} {
		ran(t, s, p, "snmp", "ok", &Observation{Facts: map[string]any{"pdu.power_watts": 500.0, "pdu.outlets": []any{outlet("1", 400), outlet("2", 100)}}})
	}
	// 800 W of the 1,000 W that the two PDUs measure are its own.
	v := find(t, s, SpaceQuery{Devices: []int64{f.both1}, PowerW: 800, RackID: f.rack})
	for _, r := range v.Racks {
		if r.Power.Now != 200 {
			t.Errorf("the rack draws %.0f W without it", r.Power.Now)
		}
	}
	if len(v.Refused) > 0 {
		t.Errorf("its own rack is refused: %+v", v.Refused)
	}
}
