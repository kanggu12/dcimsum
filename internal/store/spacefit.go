package store

import (
	"cmp"
	"maps"
	"math"
	"slices"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Which racks of those that space.go read take the devices, where in them, and what is left after it.

// load is watts that are put into a rack.
type load struct {
	ways  []*powerPart
	watts float64
}

// carries is how much of a load a part carries, with another part gone when f is not nil.
func (l *load) carries(p, f *powerPart) float64 {
	under, left := 0, 0
	for _, w := range l.ways {
		if f != nil && w.under(f) {
			continue
		}
		left++
		if w.under(p) {
			under++
		}
	}
	if under == 0 {
		return 0
	}
	return l.watts * float64(under) / float64(left)
}

// placer works out an answer.
type placer struct {
	state *spaceState
	q     *SpaceQuery
	items []spaceItem
	alike bool
	// added is what the devices put a part of the chain of power through that were given a place already, when they
	// are spread over racks, and moved how much more or less that is with another part gone.
	added map[*powerPart]float64
	moved map[[2]*powerPart]float64
}

// put counts in devices that were given a place, or with a sign of -1 takes them out again. Kept for each part and not
// looked for among all of them each time: with 200 devices in a room of 200 racks that took half a second.
func (f *placer) put(l *load, chain []*powerPart, sign float64) {
	for _, p := range chain {
		whole := l.carries(p, nil)
		f.added[p] += sign * whole
		for _, gone := range chain {
			if gone != p {
				f.moved[[2]*powerPart{p, gone}] += sign * (l.carries(p, gone) - whole)
			}
		}
	}
}

// fits is what comes of putting some of the devices into a rack.
type fits struct {
	model.SpaceRack
	reasons []model.SpaceReason
	// used are the devices by their place in the list, and warm says that the rack is warmer than its limit.
	used []int
	warm bool
	// unknown is how many of the limits asked about are not on record.
	unknown int
}

// better is the order of the racks that take the devices: those whose power holds when one side fails, then those
// not too warm, those whose limits are on record, and those where the devices stand together; of racks alike in all
// of that, the one with the most left of the limit it is nearest to. The racks come in the order of their names, which
// a stable sort keeps.
func better(a, b *fits) int {
	one := func(f *fits) int {
		n := 0
		if f.Holds == nil {
			n = 1
		} else if !*f.Holds {
			n = 2
		}
		return n
	}
	flag := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	// A rack that is planned has to be put up first.
	return cmp.Or(cmp.Compare(one(a), one(b)), cmp.Compare(flag(a.Status != "active"), flag(b.Status != "active")), cmp.Compare(flag(a.warm), flag(b.warm)), cmp.Compare(a.unknown, b.unknown),
		cmp.Compare(flag(len(a.Runs) > 1), flag(len(b.Runs) > 1)), cmp.Compare(b.Tightest.LeftPct, a.Tightest.LeftPct))
}

// racks are those that are looked at.
func (f *placer) racks() []*spaceRack {
	var out []*spaceRack
	for _, r := range f.state.racks {
		if (f.q.RoomID == 0 || r.RoomID == f.q.RoomID) && (f.q.RackID == 0 || r.RackID == f.q.RackID) {
			out = append(out, r)
		}
	}
	return out
}

// all are the devices by their place in the list.
func (f *placer) all() []int {
	out := make([]int, len(f.items))
	for i := range out {
		out[i] = i
	}
	return out
}

// whole finds the racks that take all of the devices.
func (f *placer) whole(out *model.SpaceAnswer) {
	var good []*fits
	var bad []*spaceRack
	why := map[*spaceRack]*fits{}
	for _, r := range f.racks() {
		if v := f.try(r, f.all()); len(v.reasons) > 0 {
			bad, why[r] = append(bad, r), v
		} else {
			good = append(good, v)
		}
	}
	slices.SortStableFunc(good, better)
	out.Total = int64(len(good))
	for _, v := range good[:min(len(good), f.limit())] {
		out.Racks = append(out.Racks, v.SpaceRack)
	}
	f.refuse(out, bad, why)
}

func (f *placer) limit() int { return max(f.q.Limit, 1) }

// refuse writes the racks that do not take the devices, those that take the most of them first.
func (f *placer) refuse(out *model.SpaceAnswer, bad []*spaceRack, why map[*spaceRack]*fits) {
	counts := map[string]int64{}
	list := make([]model.SpaceNo, 0, len(bad))
	for _, r := range bad {
		v := why[r]
		counts[v.reasons[0].Code]++
		n := model.SpaceNo{RackID: r.RackID, RackName: r.RackName, RoomID: r.RoomID, RoomName: r.RoomName, Reasons: v.reasons}
		if m := f.most(r, f.all()); m != nil {
			n.Takes = m.Devices
		}
		list = append(list, n)
	}
	slices.SortStableFunc(list, func(a, b model.SpaceNo) int { return cmp.Compare(b.Takes, a.Takes) })
	out.Refused = append(out.Refused, list[:min(len(list), f.limit())]...)
	for _, code := range slices.Sorted(maps.Keys(counts)) {
		out.Reasons = append(out.Reasons, model.SpaceCount{Code: code, Racks: counts[code]})
	}
	slices.SortStableFunc(out.Reasons, func(a, b model.SpaceCount) int { return cmp.Compare(b.Racks, a.Racks) })
}

// most is the most of the devices, in their order, that a rack takes; nil for none. With hold only as many as it
// takes without a part of the chain of power going over its rating when one side fails.
func (f *placer) most(r *spaceRack, items []int) *fits { return f.upTo(r, items, false) }

func (f *placer) upTo(r *spaceRack, items []int, hold bool) *fits {
	if f.q.PerRack > 0 {
		items = items[:min(len(items), int(f.q.PerRack))]
	}
	ok := func(v *fits) bool { return len(v.reasons) == 0 && (!hold || v.Holds == nil || *v.Holds) }
	if f.alike {
		// Fewer of the same are never more than more of them: found by halves, below what the rack has left of anything.
		low, high := 0, min(len(items), f.bound(r))
		var best *fits
		for low < high {
			mid := (low + high + 1) / 2
			if v := f.try(r, items[:mid]); ok(v) {
				low, best = mid, v
			} else {
				high = mid - 1
			}
		}
		return best
	}
	// Of different ones each is tried after those that went in.
	var in []int
	var best *fits
	for _, i := range items {
		if v := f.try(r, append(slices.Clone(in), i)); ok(v) {
			in, best = append(in, i), v
		}
	}
	return best
}

// bound is how many of the devices, all alike, the free units, the budget and the weight of a rack leave room for. The
// chain of power may take fewer: that is found by trying.
func (f *placer) bound(r *spaceRack) int {
	it := &f.items[0]
	taken := make([]uint8, len(r.taken))
	for u := range taken {
		taken[u] = r.taken[u] | r.held[u]
	}
	n := int64(0)
	for _, g := range freeRuns(taken, it.need()) {
		n += g.n / it.height * it.bays
	}
	for _, l := range []struct {
		limit      *float64
		used, each float64
	}{{r.limitW, r.watts + r.comingW, it.watts}, {r.limitKG, r.kg + r.comingKG, it.kg}} {
		if l.limit != nil && l.each > 0 {
			// One more than comes out of it: the levels are rounded, and the try has the last word.
			n = min(n, int64(max(*l.limit-l.used, 0)/l.each)+1)
		}
	}
	return int(n)
}

// spread puts the devices into as few racks as it takes: each time the rack that takes the most of those left, and of
// racks that take as many the better one.
func (f *placer) spread(out *model.SpaceAnswer) {
	racks := f.racks()
	// The racks that take one at least are those that could, whether they are needed or not.
	var could, bad []*spaceRack
	why := map[*spaceRack]*fits{}
	for _, r := range racks {
		if v := f.most(r, f.all()); v != nil {
			could = append(could, r)
			continue
		}
		bad, why[r] = append(bad, r), f.try(r, []int{len(f.items) - 1})
	}
	groups := [][]*spaceRack{could}
	if !f.q.AnyRoom && f.q.RoomID == 0 {
		byRoom := map[int64][]*spaceRack{}
		var rooms []int64
		for _, r := range could {
			if byRoom[r.RoomID] == nil {
				rooms = append(rooms, r.RoomID)
			}
			byRoom[r.RoomID] = append(byRoom[r.RoomID], r)
		}
		groups = nil
		for _, id := range rooms {
			groups = append(groups, byRoom[id])
		}
	}
	var best []*fits
	placed, worst := 0, 0
	for _, g := range groups {
		list := f.fill(g)
		n, at := 0, 0
		for _, v := range list {
			n += len(v.used)
			if v.Holds != nil && !*v.Holds {
				at++
			}
		}
		// The room that takes the most of them, holds in the most racks, and needs the fewest.
		if best == nil || n > placed || n == placed && (at < worst || at == worst && len(list) < len(best)) {
			best, placed, worst = list, n, at
		}
	}
	out.Total, out.Missing = int64(len(could)), int64(len(f.items)-placed)
	for _, v := range best {
		out.Racks = append(out.Racks, v.SpaceRack)
	}
	f.refuse(out, bad, why)
}

// fill gives the devices places in some racks.
func (f *placer) fill(racks []*spaceRack) []*fits {
	f.added, f.moved = map[*powerPart]float64{}, map[[2]*powerPart]float64{}
	left := f.all()
	type offer struct {
		r *spaceRack
		v *fits
	}
	look := func(r *spaceRack) *fits {
		// As many as hold when one side fails; where not one does, as many as go in.
		if v := f.upTo(r, left, true); v != nil {
			return v
		}
		return f.most(r, left)
	}
	var offers []offer
	for _, r := range racks {
		if v := look(r); v != nil {
			offers = append(offers, offer{r, v})
		}
	}
	first := func(a, b offer) int {
		holds := func(o offer) int {
			if o.v.Holds != nil && !*o.v.Holds {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(holds(a), holds(b)), cmp.Compare(len(b.v.used), len(a.v.used)), better(a.v, b.v))
	}
	var chosen []*fits
	var in []*spaceRack
	for len(left) > 0 && len(offers) > 0 {
		slices.SortStableFunc(offers, first)
		// What was put into other racks may be on the same panel by now: the first is looked at again before it is taken,
		// and goes back into the list when it takes fewer.
		v := look(offers[0].r)
		if v == nil {
			offers = offers[1:]
			continue
		}
		if len(in) > 0 && len(offers) > 1 && first(offer{offers[0].r, v}, offers[1]) > 0 {
			offers[0].v = v
			continue
		}
		in, chosen = append(in, offers[0].r), append(chosen, v)
		f.put(&load{offers[0].r.ways, f.watts(v.used)}, offers[0].r.chain, 1)
		left = slices.DeleteFunc(left, func(i int) bool { return slices.Contains(v.used, i) })
		offers = offers[1:]
	}
	// Each rack again with all the others filled: the first did not know of the last.
	for i, v := range chosen {
		own := &load{in[i].ways, f.watts(v.used)}
		f.put(own, in[i].chain, -1)
		again := f.try(in[i], v.used)
		again.reasons = nil
		chosen[i] = again
		f.put(own, in[i].chain, 1)
	}
	f.added, f.moved = nil, nil
	// In the order of the names, as someone walks along them.
	at := map[int64]int{}
	for i, r := range f.state.racks {
		at[r.RackID] = i
	}
	slices.SortStableFunc(chosen, func(a, b *fits) int { return cmp.Compare(at[a.RackID], at[b.RackID]) })
	return chosen
}

// watts is what some of the devices draw together.
func (f *placer) watts(used []int) float64 {
	sum := 0.0
	for _, i := range used {
		sum += f.items[i].watts
	}
	return sum
}

// try puts some of the devices into a rack and says why it does not take them, or what is left of it.
func (f *placer) try(r *spaceRack, used []int) *fits {
	v := &fits{SpaceRack: r.SpaceRack, used: used}
	v.Places, v.Runs, v.Feeds = []model.SpacePlace{}, []model.SpaceRun{}, []model.SpaceFeed{}
	no := func(code, what, name string, need, left *float64) {
		v.reasons = append(v.reasons, model.SpaceReason{Code: code, What: what, Name: name, Need: need, Left: left})
	}
	if r.Status == "failed" || r.Status == "decommissioning" {
		no("status", r.Status, "", nil, nil)
	}

	// The units.
	places, ok := r.pack(f.items, used)
	free := make([]uint8, r.HeightU)
	now, held := 0, 0
	for u := range free {
		free[u] = r.taken[u] | r.held[u]
		switch {
		case r.taken[u] != 0:
			now++
		case r.held[u] != 0:
			held++
		}
	}
	units := float64(0)
	if ok {
		for _, p := range places {
			for u := p.PositionU; u < p.PositionU+p.HeightU; u++ {
				// Behind another one, it takes no unit that was free.
				if free[u-1] == 0 {
					units++
					free[u-1] = 4
				}
			}
		}
		v.Places, v.Runs = places, unitRuns(places)
	} else {
		need, left := 0.0, 0.0
		for _, c := range f.cells(used) {
			need += float64(c.height)
		}
		for u := range free {
			if free[u]&f.items[used[0]].need() == 0 {
				left++
			}
		}
		no("no_units", "", "", &need, &left)
	}
	v.Devices = int64(len(used))
	high := float64(r.HeightU)
	v.Units = levelOf(&high, float64(now), float64(held), units)

	// The weight.
	kg := 0.0
	for _, i := range used {
		kg += f.items[i].kg
	}
	v.Weight = levelOf(r.limitKG, model.Kilos(r.kg), model.Kilos(r.comingKG), model.Kilos(kg))
	v.Weight.Unknown = r.unweighed
	for _, i := range used {
		if f.items[i].id != 0 && f.items[i].kg == 0 {
			// One on record of which nobody knows it, like those in the rack.
			v.Weight.Unknown++
		}
	}
	if v.Weight.Left != nil && *v.Weight.Left+v.Weight.Adds < 0 {
		// Over its limit as it is: no place for more, whatever that weighs.
		left := *v.Weight.Left + v.Weight.Adds
		no("weight", "", "", nil, &left)
	} else if kg > 0 {
		if r.limitKG == nil {
			v.unknown++
		} else if v.Weight.After > *r.limitKG {
			left := *v.Weight.Left + v.Weight.Adds
			no("weight", "", "", &v.Weight.Adds, &left)
		}
	}

	// The power: the rack's budget, and what each part of the chain it hangs on would carry.
	w := f.watts(used)
	v.Power = levelOf(r.limitW, math.Round(r.watts), math.Round(r.comingW), math.Round(w))
	v.Power.Unknown = r.unread
	v.OneFeed = len(r.ways) > 0 && f.oneFeed(r)
	if over := v.Power.Left != nil && *v.Power.Left+v.Power.Adds < 0; over || w > 0 {
		if r.limitW == nil {
			v.unknown++
		} else if over {
			left := *v.Power.Left + v.Power.Adds
			no("power", "rack", "", nil, &left)
		} else if v.Power.After > *r.limitW {
			left := *v.Power.Left + v.Power.Adds
			no("power", "rack", "", &v.Power.Adds, &left)
		}
		f.feeds(r, v, w, no)
	}
	if v.OneFeed {
		if f.q.TwoFeeds {
			no("one_feed", "", f.state.sight.name(f.shared(r)), nil, nil)
		}
		// When its one part fails, nothing of it is left.
		v.Holds = new(bool)
	}

	if r.InletC != nil && *r.InletC > r.InletMaxC {
		if v.warm = true; f.q.Cool {
			no("warm", "", "", r.InletC, &r.InletMaxC)
		}
	}
	v.Tightest = v.tightest(w > 0, kg > 0)
	return v
}

// levelOf is a limit with what is used of it.
func levelOf(limit *float64, now, held, adds float64) model.SpaceLevel {
	l := model.SpaceLevel{Limit: limit, Now: now, Held: held, Adds: adds, After: model.Kilos(now + held + adds)}
	if limit != nil {
		left := model.Kilos(*limit - l.After)
		l.Left = &left
	}
	return l
}

// shared is the part that all the PDUs of a rack come through, nil when there is none.
func (f *placer) shared(r *spaceRack) *powerPart {
	cords := make([]*powerCord, len(r.ways))
	for i, w := range r.ways {
		cords[i] = &powerCord{up: w}
	}
	return shared(cords)
}

// oneFeed is whether all of a rack's power comes through one part.
func (f *placer) oneFeed(r *spaceRack) bool { return f.shared(r) != nil }

// hung is a part of the chain of power that a rack hangs on and that has a rating, with what of it does not depend on
// how many devices are put into the rack.
type hung struct {
	p     *powerPart
	feed  model.SpaceFeed
	share float64
	// gone are the parts of the same chain that can fail without this one: what this one carries then as it is, and
	// how much of what is put into the rack comes through it.
	gone []struct {
		by          *powerPart
		base, share float64
	}
	// away is the worst that the failure of any other part does, which moves nothing of this rack.
	away   float64
	awayBy *powerPart
}

// hangs works those out, once for each rack: a search tries a rack many times.
func (f *placer) hangs(r *spaceRack) []hung {
	if r.hung != nil {
		return r.hung
	}
	one := load{r.ways, 1}
	r.hung = []hung{}
	for _, p := range r.chain {
		if p.rated == nil {
			continue
		}
		h := hung{p: p, share: one.carries(p, nil), feed: model.SpaceFeed{PowerRef: *p.ref(), Side: sideOf(p), RatedW: *p.rated}}
		if p.level == "circuit" && p.parent != nil {
			h.feed.Panel = p.parent.name
		}
		for _, gone := range r.chain {
			if gone == p || p.under(gone) {
				continue
			}
			// Its failure moves what is put into this rack as well.
			h.gone = append(h.gone, struct {
				by          *powerPart
				base, share float64
			}{gone, p.now + f.state.shifts[gone][p], one.carries(p, gone)})
		}
		for gone, d := range f.state.to[p] {
			if slices.Contains(r.chain, gone) || p.under(gone) {
				continue
			}
			// Of two as bad the one of the lower key, so that the same question has the same answer.
			if h.awayBy == nil || p.now+d > h.away || p.now+d == h.away && gone.key() < h.awayBy.key() {
				h.away, h.awayBy = p.now+d, gone
			}
		}
		r.hung = append(r.hung, h)
	}
	return r.hung
}

// feeds works out what the parts of the chain of power that a rack hangs on carry with w watts more in it.
func (f *placer) feeds(r *spaceRack, v *fits, w float64, no func(code, what, name string, need, left *float64)) {
	holds, known, rated := true, true, 0
	for _, h := range f.hangs(r) {
		one := h.feed
		one.NowW, one.AfterW = math.Round(h.p.now), math.Round(h.p.now+w*h.share+f.added[h.p])
		if !h.p.known && len(h.p.fed) > 0 {
			// It feeds devices that do not say what they draw: what it carries is not known.
			known = false
		}
		told := f.state.sight.load(h.p)
		if one.AfterW > one.RatedW {
			left := one.RatedW - one.NowW
			need := one.AfterW - one.NowW
			if told {
				no("power", one.Level, one.Name, &need, &left)
			} else {
				// That it does not take them they are told, and not what others have on it.
				no("power", one.Level, f.state.sight.name(h.p), nil, nil)
			}
		}
		one.FailsW = one.AfterW
		worse := func(by *powerPart, watts float64) {
			if watts = math.Round(watts); watts > one.FailsW {
				one.FailsW, one.IfFails = watts, f.state.sight.ref(by)
			}
		}
		for _, g := range h.gone {
			more := w*g.share + f.added[h.p]
			if f.moved != nil {
				more += f.moved[[2]*powerPart{h.p, g.by}]
			}
			worse(g.by, g.base+more)
		}
		if h.awayBy != nil {
			worse(h.awayBy, h.away+w*h.share+f.added[h.p])
		}
		one.Holds = one.FailsW <= one.RatedW
		holds = holds && one.Holds
		if rated++; told && f.state.sight.moves(h.p) {
			v.Feeds = append(v.Feeds, one)
		}
	}
	if rated > 0 && (known || !holds) {
		v.Holds = &holds
	}
}

// tightest is the limit that a rack is nearest to with the devices in it, of those that were asked about.
func (v *fits) tightest(power, weight bool) model.SpaceTight {
	out, least := model.SpaceTight{What: "units", LeftPct: 100}, int64(100)
	see := func(what, name string, limit, after float64) {
		if limit <= 0 {
			return
		}
		if pct := int64(math.Floor(100 * (limit - after) / limit)); pct < least {
			out, least = model.SpaceTight{What: what, Name: name, LeftPct: max(pct, 0)}, pct
		}
	}
	see("units", "", float64(v.HeightU), v.Units.After)
	if power && v.Power.Limit != nil {
		see("power", "", *v.Power.Limit, v.Power.After)
	}
	if weight && v.Weight.Limit != nil {
		see("weight", "", *v.Weight.Limit, v.Weight.After)
	}
	// A PDU carries what its circuit does and has its rating as a rule: of the two the circuit is named.
	for _, circuits := range []bool{true, false} {
		for i := range v.Feeds {
			if (v.Feeds[i].Level == "circuit") == circuits {
				see("feed", v.Feeds[i].Name, v.Feeds[i].RatedW, v.Feeds[i].FailsW)
			}
		}
	}
	return out
}

// cell is units that one device takes, or several side by side.
type cell struct {
	height int64
	need   uint8
	items  []int
}

// cells are the units that some of the devices take, without a place yet. Devices of one shape that share their units
// fill one before the next begins.
func (f *placer) cells(used []int) []cell { return cellsOf(f.items, used) }

func cellsOf(items []spaceItem, used []int) []cell {
	var out []cell
	for _, i := range used {
		it := &items[i]
		if n := len(out) - 1; n >= 0 && it.bays > 1 {
			if last := &out[n]; items[last.items[0]].bays == it.bays && last.height == it.height && last.need == it.need() && int64(len(last.items)) < it.bays {
				last.items = append(last.items, i)
				continue
			}
		}
		out = append(out, cell{it.height, it.need(), []int{i}})
	}
	return out
}

// run is free units without a gap.
type run struct{ from, n int64 }

// freeRuns are the units free on some faces.
func freeRuns(taken []uint8, need uint8) []run {
	var out []run
	for i, t := range taken {
		u := int64(i) + 1
		switch {
		case t&need != 0:
		case len(out) > 0 && out[len(out)-1].from+out[len(out)-1].n == u:
			out[len(out)-1].n++
		default:
			out = append(out, run{u, 1})
		}
	}
	return out
}

// pack gives some of the devices places in the free units of the rack: together in the smallest gap that takes all of
// them, so that a large one stays whole, or else in as few gaps as it takes. ok is false when they do not go in.
func (r *spaceRack) pack(items []spaceItem, used []int) (places []model.SpacePlace, ok bool) {
	cells := cellsOf(items, used)
	taken := make([]uint8, len(r.taken))
	for u := range taken {
		taken[u] = r.taken[u] | r.held[u]
	}
	at := make([]int64, len(cells))
	total, same, level := int64(0), true, true
	for _, c := range cells {
		total += c.height
		same = same && c.need == cells[0].need
		level = level && c.height == cells[0].height
	}
	// smallest is the smallest gap of at least n units, the lowest of those as small.
	smallest := func(runs []run, n int64) (int64, bool) {
		best := run{}
		for _, g := range runs {
			if g.n >= n && (best.n == 0 || g.n < best.n) {
				best = g
			}
		}
		return best.from, best.n > 0
	}
	switch from, fit := smallest(freeRuns(taken, cells[0].need), total); {
	case same && fit:
		for i, c := range cells {
			at[i], from = from, from+c.height
		}
	case same && level:
		// The largest gaps first, so that there are as few of them as can be.
		runs := freeRuns(taken, cells[0].need)
		slices.SortStableFunc(runs, func(a, b run) int { return cmp.Compare(b.n, a.n) })
		var units []int64
		for _, g := range runs {
			for u := g.from; u+cells[0].height <= g.from+g.n && len(units) < len(cells); u += cells[0].height {
				units = append(units, u)
			}
		}
		if len(units) < len(cells) {
			return nil, false
		}
		slices.Sort(units)
		copy(at, units)
	default:
		for i, c := range cells {
			from, fit := smallest(freeRuns(taken, c.need), c.height)
			if !fit {
				return nil, false
			}
			at[i] = from
			for u := from; u < from+c.height; u++ {
				taken[u-1] |= c.need
			}
		}
	}
	for i, c := range cells {
		for bay, k := range c.items {
			it := &items[k]
			places = append(places, model.SpacePlace{PositionU: at[i], HeightU: c.height, Bay: int64(bay) + 1, Bays: it.bays, DeviceID: it.id, Name: it.name})
		}
	}
	slices.SortStableFunc(places, func(a, b model.SpacePlace) int {
		return cmp.Or(cmp.Compare(a.PositionU, b.PositionU), cmp.Compare(a.Bay, b.Bay))
	})
	return places, true
}

// unitRuns are the units that places take, without the gaps.
func unitRuns(places []model.SpacePlace) []model.SpaceRun {
	out := []model.SpaceRun{}
	for _, p := range places {
		n := len(out) - 1
		switch {
		case n >= 0 && p.PositionU < out[n].PositionU+out[n].HeightU:
			// Beside the one before it, or behind it.
			out[n].HeightU = max(out[n].HeightU, p.PositionU+p.HeightU-out[n].PositionU)
		case n >= 0 && p.PositionU == out[n].PositionU+out[n].HeightU:
			out[n].HeightU += p.HeightU
		default:
			out = append(out, model.SpaceRun{PositionU: p.PositionU, HeightU: p.HeightU})
			n++
		}
		out[n].Devices++
	}
	return out
}
