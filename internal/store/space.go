package store

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The search for a rack that takes new devices: the units free for them, and what is left of the rack's power, of
// its weight and of the circuits its PDUs hang on. What is still to come counts as if it was there: reservations,
// and the devices that open work orders put in.

// SpaceQuery is what a place is looked for.
type SpaceQuery struct {
	Count, HeightU int64
	// PowerW and WeightKG are of each device, 0 where they are not said.
	PowerW, WeightKG float64
	Face             string
	// Shallow is devices that take one face of their units alone.
	Shallow bool
	// Bays is how many of them share their units side by side.
	Bays                int64
	Manufacturer, Model string
	// Devices are devices on record that a place is looked for, each as high as it is. What they draw and weigh is
	// theirs, and PowerW and WeightKG only of those that do not say.
	Devices []int64
	// RoomID is only the racks of a room, and RackID only one rack.
	RoomID, RackID int64
	// Spread puts them into as few racks as it takes, at most PerRack into each when it is not 0; all in one room
	// unless AnyRoom is set.
	Spread, AnyRoom bool
	PerRack         int64
	// TwoFeeds leaves out racks whose power comes through one part, and Cool those that are warmer than their limit.
	TwoFeeds, Cool bool
	// Without are reservations whose units count as free: the ones a place is looked for.
	Without []int64
	Limit   int
}

// drawDays is how many days back the most that a model drew is looked for (device_peaks).
const drawDays = peakHours / 24

// ModelDraw is what one device of a model draws at the most: what any of them drew here in the last 30 days, or else what
// is entered here for the model or what the library has its power supplies at. It is nil when none of them is known.
func (s *Store) ModelDraw(ctx context.Context, q querier, maker, name string) (*model.ModelDraw, error) {
	d, err := s.measuredDraw(ctx, q, maker, name)
	if err != nil || d != nil || strings.TrimSpace(name) == "" {
		return d, err
	}
	f, err := s.ModelFacts(ctx, q, maker, name)
	if err != nil {
		return nil, err
	}
	return ratedDraw(f), nil
}

// ratedDraw is what a model may draw, as somebody entered it or as the library has it.
func ratedDraw(f *model.ModelFacts) *model.ModelDraw {
	if f.MaxWatts == nil || *f.MaxWatts <= 0 {
		return nil
	}
	return &model.ModelDraw{Manufacturer: f.Manufacturer, Model: f.Model, Watts: float64(*f.MaxWatts), From: f.From["max_watts"]}
}

// measuredDraw is the most that one device of a model drew here in the last 30 days, nil when none of them was measured.
func (s *Store) measuredDraw(ctx context.Context, q querier, maker, name string) (*model.ModelDraw, error) {
	maker, name = strings.ToLower(strings.TrimSpace(maker)), strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil, nil
	}
	// What it draws now counts too: its hour may not be over.
	query, args := `SELECT d.id, d.name, d.recorded_manufacturer, d.recorded_model, ifnull(p.watts, 0), iif(n.power_ok = 1, n.power_watts, 0) FROM devices d
		LEFT JOIN device_now n ON n.device_id = d.id LEFT JOIN device_peaks p ON p.device_id = d.id
		WHERE lower(d.recorded_model) = ? AND (p.watts IS NOT NULL OR (n.power_ok = 1 AND n.power_watts IS NOT NULL))`, []any{name}
	if maker != "" {
		query, args = query+" AND lower(d.recorded_manufacturer) = ?", append(args, maker)
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY d.id", args...)
	if err != nil {
		return nil, err
	}
	out := &model.ModelDraw{Days: drawDays, From: model.FromMeasured}
	for rows.Next() {
		var m model.ModelDraw
		var peak float64
		var now sql.NullFloat64
		if err := rows.Scan(&m.DeviceID, &m.DeviceName, &m.Manufacturer, &m.Model, &peak, &now); err != nil {
			rows.Close()
			return nil, err
		}
		out.Devices++
		if w := max(peak, now.Float64); w > out.Watts || out.Devices == 1 {
			out.Manufacturer, out.Model, out.Watts, out.DeviceID, out.DeviceName = m.Manufacturer, m.Model, w, m.DeviceID, m.DeviceName
		}
	}
	if err := closeRows(rows); err != nil || out.Devices == 0 {
		return nil, err
	}
	out.Watts = math.Round(out.Watts)
	return out, nil
}

// spaceItem is one device that a place is looked for.
type spaceItem struct {
	id        int64
	name      string
	height    int64
	face      string
	deep      bool
	bays      int64
	watts, kg float64
}

// need are the faces of its units that it takes.
func (i *spaceItem) need() uint8 {
	switch {
	case i.deep:
		return 3
	case i.face == "rear":
		return 2
	}
	return 1
}

// spaceDevice is a device as the search reads it.
type spaceDevice struct {
	id, rack     int64
	unit, height int64
	face         string
	deep         bool
	kg           *float64
	status, kind string
	model        string
	watts        *float64
	// others is a device that the person does not see: it takes its units, and what it draws and weighs is not known to them.
	others bool
}

// spaceRack is a rack with what is in it and what is to come.
type spaceRack struct {
	model.SpaceRack
	limitW, limitKG *float64
	// taken and held are the faces of each unit that devices take, and that something to come takes; the first is
	// unit 1.
	taken, held []uint8
	watts, kg   float64
	// comingW and comingKG are of what is to come.
	comingW, comingKG float64
	unread, unweighed int64
	// ways are the PDUs that its devices are plugged into.
	ways  []*powerPart
	chain []*powerPart
	hung  []hung
	// reserved are the spaces of its reservations.
	reserved []Placement
}

// spaceState is all the racks at one moment, with the chain of power when it is needed.
type spaceState struct {
	racks []*spaceRack
	byID  map[int64]*spaceRack
	// shifts are what the failure of each part does to the load of the others, and to is the other way round: what
	// other parts' failures do to one.
	shifts map[*powerPart]map[*powerPart]float64
	to     map[*powerPart]map[*powerPart]float64
	power  bool
	// sight is what the person sees of the chain of power.
	sight *powerSight
}

// FindSpace looks for racks that take what q asks for.
func (s *Store) FindSpace(ctx context.Context, q SpaceQuery) (*model.SpaceAnswer, error) {
	db := s.Read()
	wish, items, err := s.wishOf(ctx, db, &q)
	if err != nil {
		return nil, err
	}
	asksPower := slices.ContainsFunc(items, func(i spaceItem) bool { return i.watts > 0 })
	st, err := s.loadSpace(ctx, db, &q, asksPower)
	if err != nil {
		return nil, err
	}
	out := &model.SpaceAnswer{Wish: *wish, Spread: q.Spread, Racks: []model.SpaceRack{}, Refused: []model.SpaceNo{}, Reasons: []model.SpaceCount{}}
	f := &placer{state: st, q: &q, items: items, alike: alike(items)}
	if q.Spread {
		f.spread(out)
	} else {
		f.whole(out)
	}
	return out, nil
}

// wishOf fills in what q leaves out: from the devices it names, or from the devices of the model.
func (s *Store) wishOf(ctx context.Context, q querier, in *SpaceQuery) (*model.SpaceWish, []spaceItem, error) {
	if in.Face == "" {
		in.Face = "front"
	}
	in.Bays = max(in.Bays, 1)
	wish := &model.SpaceWish{Face: in.Face, FullDepth: !in.Shallow, Bays: in.Bays, Manufacturer: strings.TrimSpace(in.Manufacturer), Model: strings.TrimSpace(in.Model), Kind: "server"}
	if len(in.Devices) > 0 {
		items, err := s.itemsOf(ctx, q, in, wish)
		return wish, items, err
	}
	in.Count = max(in.Count, 1)
	if wish.Model != "" {
		f, err := s.ModelFacts(ctx, q, wish.Manufacturer, wish.Model)
		if err != nil {
			return nil, nil, err
		}
		wish.Manufacturer, wish.Model, wish.Kind = f.Manufacturer, f.Model, cmp.Or(f.Kind, "server")
		// Said, a height is of these devices, which may not be as most of the model are.
		if in.HeightU == 0 && f.HeightU != nil && *f.HeightU > 0 {
			in.HeightU, in.Bays = *f.HeightU, max(f.Bays, 1)
			if f.FullDepth != nil {
				in.Shallow = !*f.FullDepth
			}
			wish.Bays, wish.FullDepth = in.Bays, !in.Shallow
		}
		if in.WeightKG == 0 && f.WeightKG != nil {
			in.WeightKG = *f.WeightKG
		}
		wish.PowerInlets = f.PowerInlets
		if in.PowerW == 0 {
			d, err := s.measuredDraw(ctx, q, wish.Manufacturer, wish.Model)
			if err != nil {
				return nil, nil, err
			}
			if d == nil {
				d = ratedDraw(f)
			}
			if d != nil {
				in.PowerW, wish.PowerFrom = d.Watts, d
			}
		}
	}
	in.HeightU = max(in.HeightU, 1)
	wish.Count, wish.HeightU = in.Count, in.HeightU
	if in.PowerW > 0 {
		wish.PowerW = &in.PowerW
	}
	if in.WeightKG > 0 {
		wish.WeightKG = &in.WeightKG
	}
	items := make([]spaceItem, in.Count)
	for i := range items {
		items[i] = spaceItem{height: in.HeightU, face: in.Face, deep: !in.Shallow, bays: in.Bays, watts: in.PowerW, kg: in.WeightKG}
	}
	return wish, items, nil
}

// itemsOf are the devices named, the tallest first: what is heavy stands at the bottom.
func (s *Store) itemsOf(ctx context.Context, q querier, in *SpaceQuery, wish *model.SpaceWish) ([]spaceItem, error) {
	devs, _, err := s.ListDevices(ctx, q, DeviceFilter{IDs: in.Devices, Sort: "name"})
	if err != nil {
		return nil, err
	}
	if len(devs) == 0 {
		return nil, &FieldError{Code: "not_found", Field: "device", Detail: "none of these devices is there"}
	}
	draws, facts := map[string]*model.ModelDraw{}, map[string]*model.ModelFacts{}
	var items []spaceItem
	for i := range devs {
		d := &devs[i]
		if d.HeightU == 0 {
			// One of no height stands beside the units, in none of them.
			continue
		}
		it := spaceItem{id: d.ID, name: d.Name, height: d.HeightU, face: d.Face, deep: d.FullDepth, bays: max(d.Bays, 1), watts: in.PowerW, kg: in.WeightKG}
		if d.WeightKG != nil {
			it.kg = *d.WeightKG
		}
		if w := d.Observed.PowerWatts; w != nil {
			it.watts = *w
		}
		key := strings.ToLower(d.RecordedManufacturer + "\x00" + d.RecordedModel)
		if d.RecordedModel != "" && it.kg == 0 {
			f, ok := facts[key]
			if !ok {
				if f, err = s.ModelFacts(ctx, q, d.RecordedManufacturer, d.RecordedModel); err != nil {
					return nil, err
				}
				facts[key] = f
			}
			if f.WeightKG != nil {
				it.kg = *f.WeightKG
			}
		}
		if d.RecordedModel != "" {
			// What it draws now may be little: its model drew more.
			m, ok := draws[key]
			if !ok {
				if m, err = s.ModelDraw(ctx, q, d.RecordedManufacturer, d.RecordedModel); err != nil {
					return nil, err
				}
				draws[key] = m
			}
			// What it may draw counts for one that was never measured: beside what others of it did draw it says little.
			if m != nil && in.PowerW == 0 && (m.From == model.FromMeasured || it.watts == 0) {
				it.watts = max(it.watts, m.Watts)
				if len(draws) == 1 {
					wish.PowerFrom = m
				}
			}
		}
		items = append(items, it)
	}
	if len(items) == 0 {
		return nil, &FieldError{Code: "invalid", Field: "device", Detail: "none of these devices stands in units"}
	}
	slices.SortStableFunc(items, func(a, b spaceItem) int { return cmp.Compare(b.height, a.height) })
	first := items[0]
	d := devs[slices.IndexFunc(devs, func(d model.Device) bool { return d.ID == first.id })]
	wish.Count, wish.Manufacturer, wish.Model, wish.Kind = int64(len(items)), d.RecordedManufacturer, d.RecordedModel, d.Kind
	// What they have in common is said once; what they differ in is not said of all.
	if alike(items) {
		wish.HeightU, wish.Face, wish.FullDepth, wish.Bays = first.height, first.face, first.deep, first.bays
		if first.watts > 0 {
			wish.PowerW = &first.watts
		}
		if first.kg > 0 {
			wish.WeightKG = &first.kg
		}
	} else {
		wish.PowerFrom = nil
		if slices.ContainsFunc(devs, func(o model.Device) bool {
			return o.RecordedModel != d.RecordedModel || o.RecordedManufacturer != d.RecordedManufacturer
		}) {
			wish.Manufacturer, wish.Model = "", ""
		}
	}
	return items, nil
}

// alike is whether all the devices are of one shape, draw as much and weigh as much.
func alike(items []spaceItem) bool {
	return !slices.ContainsFunc(items, func(i spaceItem) bool {
		a := items[0]
		return i.height != a.height || i.need() != a.need() || i.bays != a.bays || i.watts != a.watts || i.kg != a.kg
	})
}

// loadSpace reads the racks. A place is looked for in those that the person sees whole, and with everything that is in
// them: units that a device of others takes are not free, and a panel carries what hangs on it in another room. The reads are independent and go side by side: one after another they took as long as
// all of them together.
func (s *Store) loadSpace(ctx context.Context, db *sql.DB, q *SpaceQuery, power bool) (*spaceState, error) {
	var (
		st      = &spaceState{byID: map[int64]*spaceRack{}, power: power}
		devices []spaceDevice
		draws   map[int64]*rackDraw
		plan    *powerPlan
		held    []model.RackReservation
		steps   []comingStep
		inlets  map[int64]float64
		limits  map[int64]float64
		usual   float64
		whole   map[int64]bool
		seen    map[int64]bool
		orders  map[int64]bool
	)
	all := Everything(ctx)
	a := AccessOf(ctx)
	narrow := a != nil && a.Narrow()
	reads := []func() error{
		func() (err error) { st.racks, err = readSpaceRacks(all, db); return },
		func() (err error) { devices, err = readSpaceDevices(all, db); return },
		func() (err error) { draws, err = rackDraws(ctx, db, 0, answering); return },
		func() (err error) { plan, err = readSpacePlan(all, db, power); return },
		func() (err error) { held, err = queryAll[model.RackReservation](all, db, reservationQuery); return },
		func() (err error) { steps, err = readComing(all, db); return },
		func() (err error) { inlets, err = readInlets(ctx, db); return },
		func() (err error) { usual, limits, err = inletLimits(ctx, db); return },
	}
	if narrow {
		reads = append(reads,
			func() (err error) { whole, err = s.AllIDs(Wholly(ctx), db, "racks"); return },
			func() (err error) { seen, err = s.AllIDs(ctx, db, "devices"); return },
			func() (err error) { orders, err = s.AllIDs(ctx, db, "work_orders"); return })
	}
	errs := make([]error, len(reads))
	var wg sync.WaitGroup
	for i, read := range reads {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = read()
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	for _, r := range st.racks {
		st.byID[r.RackID] = r
		r.InletMaxC = usual
		if c, ok := limits[r.RoomID]; ok {
			r.InletMaxC = c
		}
		if c, ok := inlets[r.RackID]; ok {
			r.InletC = &c
		}
	}
	// The most that one device of each model draws now, for those that do not say.
	most := map[string]float64{}
	for i := range devices {
		d := &devices[i]
		d.others = narrow && !seen[d.id]
		if !d.others && d.watts != nil && d.model != "" {
			most[d.model] = max(most[d.model], *d.watts)
		}
	}
	at := map[int64]*spaceDevice{}
	for i := range devices {
		d := &devices[i]
		at[d.id] = d
		r := st.byID[d.rack]
		// Those a place is looked for leave the one they have.
		if r == nil || slices.Contains(q.Devices, d.id) {
			continue
		}
		r.put(d, draws[d.rack], most)
	}
	for id, d := range draws {
		if r := st.byID[id]; r != nil {
			r.watts = d.watts
		}
	}
	for _, id := range q.Devices {
		// They take their power along with them, as their units and their weight.
		if d := at[id]; d != nil && d.watts != nil && st.byID[d.rack] != nil {
			st.byID[d.rack].watts = max(0, st.byID[d.rack].watts-*d.watts)
		}
	}
	for i := range held {
		v := &held[i]
		r := st.byID[v.RackID]
		if r == nil || slices.Contains(q.Without, v.ID) {
			continue
		}
		open := int64(0)
		for u := v.PositionU; u < v.PositionU+v.HeightU && u <= r.HeightU; u++ {
			need := (&spaceItem{face: v.Face, deep: v.FullDepth}).need()
			if r.taken[u-1]&need == 0 {
				open++
			}
			r.held[u-1] |= need
		}
		w, kg := heldBy(&v.RackReservationInput, open)
		r.comingW, r.comingKG, r.reserved = r.comingW+w, r.comingKG+kg, append(r.reserved, holds(&v.RackReservationInput))
	}
	for _, c := range steps {
		r := st.byID[c.rack]
		if r == nil || slices.Contains(q.Devices, c.device) {
			continue
		}
		c.others = narrow && !orders[c.order]
		r.expect(&c, at[c.device], most)
	}
	st.feed(plan, at, q.Devices)
	if narrow {
		st.racks = slices.DeleteFunc(st.racks, func(r *spaceRack) bool { return !whole[r.RackID] })
	}
	var err error
	st.sight, err = sightOf(ctx, db, plan)
	return st, err
}

// readSpaceRacks reads the racks with their rooms.
func readSpaceRacks(ctx context.Context, q querier) ([]*spaceRack, error) {
	rows, err := q.QueryContext(ctx, "SELECT r.id, r.name, m.id, m.name, r.row_label, r.status, r.height_u, r.power_budget_w, r.max_weight_kg FROM racks r JOIN rooms m ON m.id = r.room_id")
	if err != nil {
		return nil, err
	}
	var out []*spaceRack
	for rows.Next() {
		r := &spaceRack{}
		r.Planned = []model.SpaceStep{}
		if err := rows.Scan(&r.RackID, &r.RackName, &r.RoomID, &r.RoomName, &r.RowLabel, &r.Status, &r.HeightU, &r.limitW, &r.limitKG); err != nil {
			rows.Close()
			return nil, err
		}
		r.taken, r.held = make([]uint8, r.HeightU), make([]uint8, r.HeightU)
		out = append(out, r)
	}
	// In the order people know them by, which is that of racks that are alike otherwise.
	slices.SortFunc(out, func(a, b *spaceRack) int {
		return cmp.Or(naturalCompare(a.RoomName, b.RoomName), naturalCompare(a.RackName, b.RackName), cmp.Compare(a.RackID, b.RackID))
	})
	return out, closeRows(rows)
}

// readSpaceDevices reads every device, with what it draws while its BMC answers. Those in no rack are read for the
// chain of power.
func readSpaceDevices(ctx context.Context, q querier) ([]spaceDevice, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.id, ifnull(d.rack_id, 0), ifnull(d.position_u, 0), d.height_u, d.face, d.full_depth, d.weight_kg, d.status, d.kind,
		d.recorded_manufacturer, d.recorded_model, n.power_watts FROM devices d LEFT JOIN device_now n ON n.device_id = d.id AND `+counts("power"), seenSince(), answering)
	if err != nil {
		return nil, err
	}
	var out []spaceDevice
	// The names of the models are few and are said again and again.
	keys := map[[2]string]string{}
	for rows.Next() {
		var d spaceDevice
		var maker, name sql.RawBytes
		if err := rows.Scan(&d.id, &d.rack, &d.unit, &d.height, &d.face, &d.deep, &d.kg, &d.status, &d.kind, &maker, &name, &d.watts); err != nil {
			rows.Close()
			return nil, err
		}
		if len(name) > 0 {
			pair := [2]string{string(maker), string(name)}
			key, ok := keys[pair]
			if !ok {
				key = strings.ToLower(pair[0] + "\x00" + pair[1])
				keys[pair] = key
			}
			d.model = key
		}
		out = append(out, d)
	}
	return out, closeRows(rows)
}

// put counts a device in.
func (r *spaceRack) put(d *spaceDevice, draw *rackDraw, most map[string]float64) {
	if d.unit > 0 {
		need := (&spaceItem{face: d.face, deep: d.deep}).need()
		for u := d.unit; u < d.unit+d.height && u <= r.HeightU; u++ {
			r.taken[u-1] |= need
		}
	}
	if d.others {
		r.unweighed, r.unread = r.unweighed+1, r.unread+1
		return
	}
	if d.kg != nil {
		r.kg += *d.kg
	} else {
		r.unweighed++
	}
	// A panel draws nothing, and a PDU what is plugged into it.
	if d.watts != nil || !slices.Contains([]string{"server", "storage", "switch", "other"}, d.kind) {
		return
	}
	coming := d.status == "planned" || d.status == "staged"
	if !coming && (!usesPower(d.status) || draw != nil && draw.metered) {
		// Off, or in what the rack's PDUs measure.
		return
	}
	if w := most[d.model]; w > 0 {
		r.comingW += w
	} else {
		r.unread++
	}
}

// comingStep is a device that a step of an open work order puts into a rack.
type comingStep struct {
	rack, device int64
	order        int64
	title, name  string
	at           Placement
	kg           *float64
	model        string
	// others is a step of a work order that the person does not see.
	others bool
}

// readComing reads the steps still to be done that put a device in or move one: of drafts too, as somebody counts on
// the units.
func readComing(ctx context.Context, q querier) ([]comingStep, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.kind, o.id, o.title, ifnull(d.name, ''), s.rack_id, s.position_u, s.face, s.plan, ifnull(d.id, 0), ifnull(d.height_u, 0), ifnull(d.full_depth, 1), ifnull(d.bays, 1), ifnull(d.bay, 1), d.weight_kg
		FROM work_steps s JOIN work_orders o ON o.id = s.work_order_id LEFT JOIN devices d ON d.id = s.device_id
		WHERE s.done_at IS NULL AND o.state IN ('draft', 'planned', 'under_way') AND s.kind IN ('move', 'install') AND s.rack_id IS NOT NULL AND s.position_u IS NOT NULL ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	var out []comingStep
	for rows.Next() {
		var c comingStep
		var kind, plan string
		if err := rows.Scan(&kind, &c.order, &c.title, &c.name, &c.rack, &c.at.PositionU, &c.at.Face, &plan, &c.device, &c.at.HeightU, &c.at.FullDepth, &c.at.Bays, &c.at.Bay, &c.kg); err != nil {
			rows.Close()
			return nil, err
		}
		if kind == "install" {
			var in model.DeviceInput
			if json.Unmarshal([]byte(plan), &in) != nil {
				continue
			}
			c.name = in.Name
			c.at.HeightU, c.at.FullDepth, c.at.Bays, c.at.Bay, c.kg = in.HeightU, in.FullDepth, in.Bays, in.Bay, in.WeightKG
			if in.RecordedModel != "" {
				c.model = strings.ToLower(in.RecordedManufacturer + "\x00" + in.RecordedModel)
			}
		}
		out = append(out, c)
	}
	return out, closeRows(rows)
}

// expect counts in what a work order puts into the rack. Into units that are reserved comes what they are reserved for,
// which is counted already.
func (r *spaceRack) expect(c *comingStep, d *spaceDevice, most map[string]float64) {
	need := (&spaceItem{face: c.at.Face, deep: c.at.FullDepth}).need()
	for u := max(c.at.PositionU, 1); u < c.at.PositionU+c.at.HeightU && u <= r.HeightU; u++ {
		r.held[u-1] |= need
	}
	if slices.ContainsFunc(r.reserved, func(p Placement) bool { return Overlaps(p, c.at) }) {
		return
	}
	if c.others {
		// Its units are taken, and by what is not said.
		c.order, c.title, c.name = 0, "", ""
	}
	if c.at.HeightU > 0 {
		r.Planned = append(r.Planned, model.SpaceStep{WorkOrderID: c.order, WorkOrder: c.title, Name: c.name, PositionU: c.at.PositionU, HeightU: c.at.HeightU, Face: c.at.Face, FullDepth: c.at.FullDepth})
	}
	if d != nil && d.rack == r.RackID {
		// It stands in this rack already, in other units.
		return
	}
	if c.others {
		r.unweighed, r.unread = r.unweighed+1, r.unread+1
		return
	}
	if c.kg != nil {
		r.comingKG += *c.kg
	} else {
		r.unweighed++
	}
	switch {
	case d != nil && d.watts != nil:
		r.comingW += *d.watts
	case c.model != "" && most[c.model] > 0:
		r.comingW += most[c.model]
	default:
		r.unread++
	}
}

// readInlets are the warmest inlets of the racks, from the BMCs that still answer.
func readInlets(ctx context.Context, q querier) (map[int64]float64, error) {
	rows, err := q.QueryContext(ctx, `SELECT d.rack_id, max(n.inlet_temp) FROM device_now n JOIN devices d ON d.id = n.device_id
		WHERE d.rack_id IS NOT NULL AND n.inlet_temp IS NOT NULL AND n.bmc_ok = 1 AND n.bmc_seen_at >= ? GROUP BY d.rack_id`, seenSince())
	if err != nil {
		return nil, err
	}
	out := map[int64]float64{}
	for rows.Next() {
		var rack int64
		var c float64
		if err := rows.Scan(&rack, &c); err != nil {
			rows.Close()
			return nil, err
		}
		out[rack] = c
	}
	return out, closeRows(rows)
}

// inletLimits is where an inlet is too warm: by the settings, and in the rooms that have a limit of their own.
func inletLimits(ctx context.Context, q querier) (usual float64, rooms map[int64]float64, err error) {
	l, err := Limits(ctx, q)
	if err != nil {
		return 0, nil, err
	}
	rows, err := q.QueryContext(ctx, "SELECT room_id, limits FROM place_limits WHERE room_id IS NOT NULL")
	if err != nil {
		return 0, nil, err
	}
	rooms = map[int64]float64{}
	for rows.Next() {
		var room int64
		var v string
		if err := rows.Scan(&room, &v); err != nil {
			rows.Close()
			return 0, nil, err
		}
		own := map[string]float64{}
		_ = json.Unmarshal([]byte(v), &own)
		if c, ok := own["inlet_warning_c"]; ok {
			rooms[room] = c
		}
	}
	return l.InletWarning, rooms, closeRows(rows)
}

// readSpacePlan reads the chain of power: its parts alone, or with loads the cords and what the PDUs measure. What
// the devices draw is read with the devices.
func readSpacePlan(ctx context.Context, db *sql.DB, loads bool) (*powerPlan, error) {
	pl, pdus, sources, err := loadPowerParts(ctx, db)
	if err != nil || !loads {
		return pl, err
	}
	var cords, meters error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		meters = readPDUs(ctx, db, pdus, answering)
	}()
	cords = readCords(ctx, db, pl, pdus, sources, 0)
	wg.Wait()
	if cords != nil || meters != nil {
		return nil, cmp.Or(cords, meters)
	}
	return pl, readSupplies(ctx, db, pl, 0)
}

// feed ties the racks to the chain of power and works out what its parts carry, with what is to come in every rack.
// leaving are the devices that a place is looked for: what they draw is put onto the parts of the place that is found.
func (st *spaceState) feed(pl *powerPlan, at map[int64]*spaceDevice, leaving []int64) {
	var upses []*powerPart
	add := func(r *spaceRack, p *powerPart) {
		if !slices.Contains(r.ways, p) {
			r.ways = append(r.ways, p)
		}
	}
	for _, p := range pl.parts {
		if p.level != "pdu" || p.rackID == nil || !slices.Contains([]string{"active", "planned", "staged"}, p.status) {
			continue
		}
		r := st.byID[*p.rackID]
		if d := at[p.device]; d != nil && d.kind == "ups" {
			upses = append(upses, p)
		} else if r != nil {
			add(r, p)
		}
	}
	// A UPS in a rack feeds it where it has no PDU; one that it has is plugged into the UPS, or beside it.
	for _, p := range upses {
		if r := st.byID[*p.rackID]; r != nil && len(r.ways) == 0 {
			add(r, p)
		}
	}
	if st.power {
		// What was read of the devices, in place of asking for it again.
		away := map[*spaceRack]bool{}
		for _, r := range st.racks {
			away[r] = len(r.ways) == 0
		}
		for _, u := range pl.order {
			d := at[u.id]
			if d == nil {
				continue
			}
			u.status, u.kind, u.watts = d.status, d.kind, d.watts
			if u.watts == nil {
				u.watts = measuredAtOutlets(u.cords)
			}
			if u.watts != nil && slices.Contains(leaving, u.id) {
				if r := st.byID[d.rack]; r != nil && d.watts == nil {
					// Known by its outlets alone, it is in what the PDUs of the rack measure.
					r.watts = max(0, r.watts-*u.watts)
				}
				u.leave()
			}
			// A rack without a PDU of its own is fed by those its devices are plugged into.
			if r := st.byID[d.rack]; r != nil && away[r] {
				for _, c := range u.cords {
					if c.up != nil {
						add(r, c.up)
					}
				}
			}
		}
		pl.weigh()
		st.await(pl)
		st.shifts, st.to = map[*powerPart]map[*powerPart]float64{}, map[*powerPart]map[*powerPart]float64{}
		for _, f := range pl.parts {
			st.shifts[f] = pl.fail(f, false).diff
			for p, d := range st.shifts[f] {
				if d < 0.5 {
					continue
				}
				if st.to[p] == nil {
					st.to[p] = map[*powerPart]float64{}
				}
				st.to[p][f] = d
			}
		}
	}
	for _, r := range st.racks {
		for _, w := range r.ways {
			for p := w; p != nil; p = p.parent {
				if !slices.Contains(r.chain, p) {
					r.chain = append(r.chain, p)
				}
			}
		}
	}
}

// leave takes what a device draws off the parts it is plugged into: off what a PDU measures, and out of what is added
// up for the others.
func (u *powerUser) leave() {
	live := u.live()
	for _, c := range live {
		if c.up != nil && c.up.measured {
			c.up.now = max(0, c.up.now-*u.watts/float64(len(live)))
		}
	}
	u.watts = new(float64)
}

// await puts what is to come in each rack onto the parts that will feed it: a device of its own with a cord to each of
// the rack's PDUs, which carry even parts of it.
func (st *spaceState) await(pl *powerPlan) {
	for _, r := range st.racks {
		if r.comingW <= 0 || len(r.ways) == 0 {
			continue
		}
		u := &powerUser{watts: &r.comingW, status: "active"}
		seen := map[*powerPart]bool{}
		part := r.comingW / float64(len(r.ways))
		for _, w := range r.ways {
			u.cords = append(u.cords, &powerCord{up: w})
			for p := w; p != nil; p = p.parent {
				p.now += part
				if !seen[p] {
					seen[p] = true
					pl.through[p] = append(pl.through[p], u)
				}
			}
		}
	}
}
