package store

import (
	"math"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// The arithmetic of the energy report (energy.go), apart from where its numbers come from. The hours of a report are
// counted from the first of them on, and an hour that nobody read is NaN: it is not zero, and nothing is made up for it.
//
// Three rules hold everywhere. What the facility took is set against what the devices drew in the same places and the
// same time, never against another. A place has one source for a month, its own before that of the places in it, so that
// nothing counts twice. And beside every number is of how much it was read.

// energySpan is a month of a report.
type energySpan struct {
	month string
	// lo is its first hour in the report and end the one after its last that is over.
	lo, end int
	// hours is how many the whole month has: 743 or 745 where the clocks change in it.
	hours int64
}

// energySpans are the months from one to another in a time zone, the first hour of the report and how many hours of it
// are over. over is the last hour that is. An hour belongs to the month that it begins in, also in a zone that is half
// an hour off.
func energySpans(from, to time.Time, loc *time.Location, over int64) (first int64, n int, out []energySpan) {
	hourAt := func(t time.Time) int64 {
		// The first whole hour from a time on.
		return -floorDiv(-t.UnixMilli(), hourMS)
	}
	start := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, loc)
	first = hourAt(start)
	for !start.After(time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, loc)) {
		next := time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, loc)
		lo, hi := hourAt(start), hourAt(next)
		s := energySpan{month: start.Format("2006-01"), lo: int(lo - first), hours: hi - lo}
		s.end = max(s.lo, int(min(hi, over+1)-first))
		out = append(out, s)
		n = s.end
		start = next
	}
	return first, n, out
}

// energyLine is what the devices of a place drew in each hour.
type energyLine struct {
	// watts are of whatever was read of it, and whole the same in the hours in which all of it was: of a site, every room
	// that there was. An average, and what a PUE divides by, are of whole hours alone.
	watts, whole []float64
	// peak is the highest power within each hour.
	peak []float64
}

func noHours(n int) []float64 {
	out := make([]float64, n)
	for i := range out {
		out[i] = math.NaN()
	}
	return out
}

func newEnergyLine(n int) *energyLine {
	return &energyLine{watts: noHours(n), whole: noHours(n), peak: noHours(n)}
}

// is tells whether an hour has a value.
func is(v float64) bool { return v == v }

// energyFacility is what says of a place what its whole facility took.
type energyFacility struct {
	bills map[string]*model.EnergyBill
	// meters is their power added up in the hours in which all of them were read, and nil for a place without any.
	meters []float64
}

// energyRates are what cost and carbon dioxide are worked out by, nil where the settings do not say it.
type energyRates struct{ price, co2 *float64 }

// useOf is a place in a month by what is known of the place itself.
func useOf(line *energyLine, fac energyFacility, m energySpan, rates energyRates) model.EnergyUse {
	u := model.EnergyUse{HoursOf: int64(m.end - m.lo)}
	// Added up in watt-hours: a watt for an hour is one.
	var drawn, whole float64
	for h := m.lo; h < m.end; h++ {
		if w := line.watts[h]; is(w) {
			drawn += w
			top := w
			if p := line.peak[h]; is(p) && p > top {
				top = p
			}
			if u.PeakW == nil || top > *u.PeakW {
				u.PeakW = &top
			}
		}
		if w := line.whole[h]; is(w) {
			whole += w
			u.Hours++
		}
	}
	u.ITKWh, u.TotalKWh = drawn/1000, drawn/1000
	if u.Hours > 0 {
		w := whole / float64(u.Hours)
		u.AverageW = &w
	}
	bill := fac.bills[m.month]
	switch {
	case bill != nil:
		// The bill is of the whole month, and so is what it is set against: the hours that were not read count as the
		// average of those that were.
		kwh := bill.KWh
		u.FacilityKWh, u.FacilityFrom, u.TotalKWh = &kwh, "bill", kwh
		if u.AverageW != nil {
			setPUE(&u, kwh, *u.AverageW*float64(m.hours)/1000)
		}
	case fac.meters != nil:
		var taken, both, against, without float64
		for h := m.lo; h < m.end; h++ {
			f, w := fac.meters[h], line.whole[h]
			switch {
			case !is(f):
				// What the devices drew then is all that is known of the hour.
				if is(line.watts[h]) {
					without += line.watts[h]
				}
				continue
			case is(w):
				both, against = both+f, against+w
			}
			taken += f
			u.FacilityHours++
		}
		if u.FacilityHours == 0 {
			break
		}
		kwh := taken / 1000
		u.FacilityKWh, u.FacilityFrom, u.TotalKWh = &kwh, "meters", kwh+without/1000
		setPUE(&u, both/1000, against/1000)
	}
	split(&u)
	if bill != nil && bill.Cost != nil {
		cost := *bill.Cost
		u.Cost = &cost
	} else if rates.price != nil && u.TotalKWh > 0 {
		cost := u.TotalKWh * *rates.price
		u.Cost = &cost
	}
	carbon(&u, rates)
	return u
}

// setPUE sets what the facility took against what the devices drew, both of the same places and the same time.
func setPUE(u *model.EnergyUse, facility, it float64) {
	if facility > 0 && it > 0 {
		v := facility / it
		u.PUE, u.PUEFacilityKWh, u.PUEITKWh = &v, facility, it
	}
}

// split tells how much of what the facility took did not go to its devices, by its PUE. Without one nobody can say, and
// a PUE under 1 is of meters that do not have all of the devices on them: then nothing is left over.
func split(u *model.EnergyUse) {
	switch {
	case u.FacilityKWh == nil:
	case u.PUE == nil:
		u.UnsplitKWh = *u.FacilityKWh
	case *u.PUE > 1:
		u.OtherKWh = *u.FacilityKWh * (1 - 1 / *u.PUE)
	}
}

func carbon(u *model.EnergyUse, rates energyRates) {
	if rates.co2 != nil && u.TotalKWh > 0 {
		kg := u.TotalKWh * *rates.co2 / 1000
		u.CO2KG = &kg
	}
}

// togetherOf is a place in a month by the places in it: a site without a bill or a meter of its own by its rooms, and
// everything by its sites. own is what is known of the place itself, whose devices it is.
func togetherOf(own model.EnergyUse, parts []model.EnergyUse, rates energyRates) model.EnergyUse {
	u := own
	u.TotalKWh, u.Cost, u.CO2KG = 0, nil, nil
	var facility, both, against float64
	for _, p := range parts {
		if p.FacilityKWh != nil {
			facility += *p.FacilityKWh
			both, against = both+p.PUEFacilityKWh, against+p.PUEITKWh
			u.FacilityFrom = "places"
			// The least of those with meters: it is no more hours than these in which all of them were read.
			if p.FacilityHours > 0 && (u.FacilityHours == 0 || p.FacilityHours < u.FacilityHours) {
				u.FacilityHours = p.FacilityHours
			}
		}
		u.TotalKWh, u.OtherKWh, u.UnsplitKWh = u.TotalKWh+p.TotalKWh, u.OtherKWh+p.OtherKWh, u.UnsplitKWh+p.UnsplitKWh
		addCost(&u, p)
	}
	if u.FacilityFrom != "" {
		u.FacilityKWh = &facility
		setPUE(&u, both, against)
	}
	// Of no part is as good as not worked out.
	u.CostPartly = u.CostPartly && u.Cost != nil
	carbon(&u, rates)
	return u
}

// addCost adds what a part of the energy cost, and notes when it is not known of every part.
func addCost(u *model.EnergyUse, p model.EnergyUse) {
	switch {
	case p.Cost != nil:
		sum := *p.Cost
		if u.Cost != nil {
			sum += *u.Cost
		}
		u.Cost = &sum
		u.CostPartly = u.CostPartly || p.CostPartly
	case p.TotalKWh > 0:
		u.CostPartly = true
	}
}

// overMonths is a place over all months of a report, out of what it is in each.
func overMonths(months []model.EnergyMonth, rates energyRates) (u model.EnergyUse, known int64) {
	var facility, both, against, average float64
	for i := range months {
		m := &months[i].EnergyUse
		u.ITKWh, u.TotalKWh, u.OtherKWh, u.UnsplitKWh = u.ITKWh+m.ITKWh, u.TotalKWh+m.TotalKWh, u.OtherKWh+m.OtherKWh, u.UnsplitKWh+m.UnsplitKWh
		u.Hours, u.HoursOf = u.Hours+m.Hours, u.HoursOf+m.HoursOf
		if m.AverageW != nil {
			average += *m.AverageW * float64(m.Hours)
		}
		u.PeakW = higher(u.PeakW, m.PeakW)
		u.Rooms = max(u.Rooms, m.Rooms)
		addCost(&u, *m)
		if m.FacilityKWh == nil {
			continue
		}
		known++
		facility, both, against = facility+*m.FacilityKWh, both+m.PUEFacilityKWh, against+m.PUEITKWh
		u.FacilityHours += m.FacilityHours
		switch u.FacilityFrom {
		case "", m.FacilityFrom:
			u.FacilityFrom = m.FacilityFrom
		default:
			u.FacilityFrom = "mixed"
		}
		// The fewest of any month with one, so that the year does not look better covered than its worst month.
		if known == 1 || m.RoomsKnown < u.RoomsKnown {
			u.RoomsKnown = m.RoomsKnown
		}
	}
	if u.Hours > 0 {
		w := average / float64(u.Hours)
		u.AverageW = &w
	}
	if known > 0 {
		u.FacilityKWh = &facility
		setPUE(&u, both, against)
	}
	u.CostPartly = u.CostPartly && u.Cost != nil
	carbon(&u, rates)
	return u, known
}

// energyRoom is a room of a report, and energySite a site with its rooms.
type energyRoom struct {
	id   int64
	name string
	line *energyLine
	fac  energyFacility
	// from and to are the first and the last hour in which it had something that says what it draws, whether it was read in
	// all of them or not; from is past to for a room that never had. It is these hours that a site needs it in.
	from, to int
	// usual is what it drew on average when it was last read, and NaN for a room that nobody knows it of.
	usual  float64
	meters int64
}

type energySite struct {
	id     int64
	name   string
	fac    energyFacility
	rooms  []*energyRoom
	meters int64
	// partly is a site of which the person sees some rooms and not the whole: it has no line of its own.
	partly bool
}

// slight is how much of a site may be missing in an hour that still counts as whole: a closet whose one server is off does
// not take the PUE from the halls beside it, which it changes by no more than that.
const slight = 0.05

// roomsTogether adds rooms up hour by hour. all is what everything drew where that is known, or nil: a part of it was
// never higher.
func roomsTogether(rooms []*energyRoom, n int, all *energyLine) *energyLine {
	out := newEnergyLine(n)
	for h := range n {
		sum, peak, missing, some, whole := 0.0, 0.0, 0.0, false, true
		for _, r := range rooms {
			w := r.line.watts[h]
			if !is(w) {
				// Out for an hour, and there: the sum is not of the whole site. Before it had anything, and after, it takes
				// nothing.
				if h >= r.from && h <= r.to {
					whole, missing = whole && is(r.usual), missing+r.usual
				}
				continue
			}
			some, sum = true, sum+w
			if p := r.line.peak[h]; is(p) && p > w {
				w = p
			}
			// The highest of each is of another moment of the hour.
			peak += w
		}
		if !some {
			continue
		}
		if all != nil && is(all.peak[h]) && peak > all.peak[h] {
			peak = all.peak[h]
		}
		out.watts[h], out.peak[h] = sum, max(sum, peak)
		if whole && missing <= slight*(sum+missing) {
			out.whole[h] = sum
		}
	}
	return out
}

// restOf is what everything drew beyond its rooms: devices that stand in none, and rooms that are gone. Rounding is
// nothing.
func restOf(all, rooms *energyLine) (*energyLine, bool) {
	out, some := newEnergyLine(len(all.watts)), false
	for h, w := range all.watts {
		if !is(w) {
			continue
		}
		if r := rooms.watts[h]; is(r) {
			w -= r
		}
		if w > 0.5 {
			out.watts[h], out.whole[h], some = w, w, true
		}
	}
	return out, some
}

// energyPlaces is the report: everything, each site with its rooms, and what is in none. all is what is kept of
// everything, nil for a person who sees a part of it: theirs is their rooms together.
func energyPlaces(sites []*energySite, all *energyLine, n int, spans []energySpan, rates energyRates) []model.EnergyPlace {
	var every []*energyRoom
	for _, s := range sites {
		every = append(every, s.rooms...)
	}
	rooms := roomsTogether(every, n, all)
	var rest *energyLine
	if all == nil {
		all = rooms
	} else {
		if line, some := restOf(all, rooms); some {
			rest = line
		}
		// An hour is whole when every room was read, also when there is something beside them.
		none := len(every) == 0
		for h := range n {
			if none || is(rooms.whole[h]) || !is(rooms.watts[h]) && !anyRoom(every, h) {
				all.whole[h] = all.watts[h]
			}
		}
	}
	top := model.EnergyPlace{Kind: "all", Months: make([]model.EnergyMonth, len(spans))}
	out := []model.EnergyPlace{top}
	parts := make([][]model.EnergyUse, len(spans))
	counts := make([][2]int64, len(spans))
	for _, s := range sites {
		line := roomsTogether(s.rooms, n, all)
		site := model.EnergyPlace{Kind: "site", EnergyOf: model.EnergyOf{SiteID: &s.id}, SiteName: s.name, Meters: s.meters}
		own := make([]model.EnergyPlace, len(s.rooms))
		for i, r := range s.rooms {
			own[i] = model.EnergyPlace{Kind: "room", EnergyOf: model.EnergyOf{RoomID: &r.id}, SiteName: s.name, RoomName: r.name, Meters: r.meters}
		}
		for i, m := range spans {
			u := useOf(line, s.fac, m, rates)
			var inside []model.EnergyUse
			var there, known int64
			for j, r := range s.rooms {
				v := useOf(r.line, r.fac, m, rates)
				own[j].Months = append(own[j].Months, model.EnergyMonth{Month: m.month, EnergyUse: v})
				if v.Hours == 0 && v.FacilityKWh == nil {
					// A store room, or one that was not there yet.
					continue
				}
				there++
				if v.FacilityKWh != nil {
					known++
				}
				inside = append(inside, v)
			}
			if u.FacilityKWh != nil {
				// Its own is of all its rooms, and theirs are in it.
				known = there
			} else {
				u = togetherOf(u, inside, rates)
			}
			u.Rooms, u.RoomsKnown = there, known
			counts[i][0], counts[i][1] = counts[i][0]+there, counts[i][1]+known
			site.Months = append(site.Months, model.EnergyMonth{Month: m.month, EnergyUse: u})
			parts[i] = append(parts[i], u)
		}
		if !s.partly {
			out = append(out, site)
		}
		out = append(out, own...)
	}
	left := model.EnergyPlace{Kind: "rest"}
	for i, m := range spans {
		inside := parts[i]
		if rest != nil {
			r := useOf(rest, energyFacility{}, m, rates)
			// How high it was at once is not known: what is kept is of everything and of the rooms.
			r.PeakW = nil
			for _, p := range parts[i] {
				if p.FacilityKWh != nil {
					// Where it stands nobody has said, and it may well be behind that meter or on that bill.
					r.TotalKWh, r.Cost, r.CO2KG = 0, nil, nil
				}
			}
			left.Months = append(left.Months, model.EnergyMonth{Month: m.month, EnergyUse: r})
			inside = append(inside, r)
		}
		u := togetherOf(useOf(all, energyFacility{}, m, rates), inside, rates)
		u.Rooms, u.RoomsKnown = counts[i][0], counts[i][1]
		out[0].Months[i] = model.EnergyMonth{Month: m.month, EnergyUse: u}
	}
	if rest != nil {
		out = append(out, left)
	}
	for i := range out {
		p := &out[i]
		if p.Months == nil {
			p.Months = []model.EnergyMonth{}
		}
		p.EnergyUse, p.MonthsKnown = overMonths(p.Months, rates)
		roundUse(&p.EnergyUse)
		for j := range p.Months {
			roundUse(&p.Months[j].EnergyUse)
		}
	}
	return out
}

// anyRoom tells whether a room was there in an hour.
func anyRoom(rooms []*energyRoom, h int) bool {
	for _, r := range rooms {
		if h >= r.from && h <= r.to {
			return true
		}
	}
	return false
}

// roundUse rounds what is told to a thousandth, once all of it is worked out. A PUE keeps more: a page writes two digits
// of it, and 1.3549 that was made 1.355 first would be 1.36 there.
func roundUse(u *model.EnergyUse) {
	if u.PUE != nil {
		v := math.Round(*u.PUE*1e6) / 1e6
		u.PUE = &v
	}
	for _, v := range []*float64{&u.ITKWh, &u.PUEFacilityKWh, &u.PUEITKWh, &u.TotalKWh, &u.OtherKWh, &u.UnsplitKWh} {
		*v = round3(*v)
	}
	for _, v := range []**float64{&u.AverageW, &u.PeakW, &u.FacilityKWh, &u.Cost, &u.CO2KG} {
		*v = rounded(*v)
	}
}
