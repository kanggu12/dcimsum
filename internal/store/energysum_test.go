package store

import (
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// monthOf is a month of so many hours that is over, from the first hour of a report on.
func monthOf(name string, lo int, hours int64) energySpan {
	return energySpan{month: name, lo: lo, end: lo + int(hours), hours: hours}
}

// steady is a power in the hours from one up to another of n, and nothing in the others.
func steady(n int, watts float64, from, to int) []float64 {
	out := noHours(n)
	for h := from; h < to; h++ {
		out[h] = watts
	}
	return out
}

// drawing is a room that drew a power in the hours from one up to another, and was there in all of them.
func drawing(id int64, name string, watts []float64) *energyRoom {
	r := &energyRoom{id: id, name: name, line: &energyLine{watts: watts, whole: watts, peak: noHours(len(watts))}, from: 0, to: len(watts) - 1}
	sum, n := 0.0, 0.0
	for _, w := range watts {
		if is(w) {
			sum, n = sum+w, n+1
		}
	}
	// Of none that was read it is NaN, as in a report.
	r.usual = sum / n
	return r
}

func billOf(kwh float64, cost *float64, months ...string) map[string]*model.EnergyBill {
	out := map[string]*model.EnergyBill{}
	for _, m := range months {
		out[m] = &model.EnergyBill{Month: m, KWh: kwh, Cost: cost}
	}
	return out
}

// near fails a test when a number is not what it was worked out to be by hand.
func near(t *testing.T, what string, got *float64, want float64) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is not there, want %v", what, want)
	} else if math.Abs(*got-want) > 0.0011 {
		t.Errorf("%s is %v, want %v", what, *got, want)
	}
}

func absent(t *testing.T, what string, got *float64) {
	t.Helper()
	if got != nil {
		t.Errorf("%s is %v, want none", what, *got)
	}
}

func energyOf(p []model.EnergyPlace, kind, name string) *model.EnergyPlace {
	for i := range p {
		if p[i].Kind == kind && (name == "" || p[i].RoomName == name || kind == "site" && p[i].SiteName == name) {
			return &p[i]
		}
	}
	return nil
}

// A month has the hours that begin in it by the clocks of the installation: one fewer when they go forward in it and
// one more when they go back.
func TestEnergyMonthsOfAZone(t *testing.T) {
	zone := func(name string) *time.Location {
		z, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return z
	}
	day := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		zone     string
		from, to time.Time
		hours    []int64
	}{
		{"Europe/Berlin", day(2027, 1), day(2027, 4), []int64{744, 672, 743, 720}},
		{"Europe/Berlin", day(2027, 10), day(2027, 11), []int64{745, 720}},
		{"America/New_York", day(2027, 3), day(2027, 3), []int64{743}},
		{"Asia/Seoul", day(2028, 2), day(2028, 3), []int64{696, 744}},
		// Half an hour off: an hour is of the month in which it begins.
		{"Asia/Kolkata", day(2027, 6), day(2027, 7), []int64{720, 744}},
		{"Australia/Lord_Howe", day(2027, 4), day(2027, 4), []int64{721}},
	} {
		z := zone(c.zone)
		first, n, spans := energySpans(c.from, c.to, z, 1<<40)
		if len(spans) != len(c.hours) {
			t.Fatalf("%s: %d months", c.zone, len(spans))
		}
		at := 0
		for i, m := range spans {
			if m.hours != c.hours[i] || m.lo != at || int64(m.end-m.lo) != m.hours {
				t.Errorf("%s: %+v, want %d hours from %d on", c.zone, m, c.hours[i], at)
			}
			at = m.end
		}
		if n != at {
			t.Errorf("%s: %d hours in all, want %d", c.zone, n, at)
		}
		start := time.UnixMilli(first * hourMS).In(z)
		if local := time.Date(c.from.Year(), c.from.Month(), 1, 0, 0, 0, 0, z); start.Before(local) || start.Sub(local) >= time.Hour {
			t.Errorf("%s begins at %s", c.zone, start)
		}
	}
	// Of the month that is running the hours that are over, and of one to come none. Thirty hours of March in Seoul are
	// over: from 15:00 UTC on the day before.
	over := time.Date(2027, 2, 28, 15, 0, 0, 0, time.UTC).UnixMilli()/hourMS + 29
	_, n, spans := energySpans(day(2027, 3), day(2027, 4), zone("Asia/Seoul"), over)
	if n != 744 || spans[0].end-spans[0].lo != 30 || spans[0].hours != 744 || spans[1].end != spans[1].lo || spans[1].hours != 720 {
		t.Errorf("%d hours, %+v", n, spans)
	}
}

// 72,851 kWh for 53,768 are a PUE of 1.3549, which a page writes as 1.35. Told as 1.355 it would become 1.36 there.
func TestPUEIsRoundedOnce(t *testing.T) {
	line := &energyLine{watts: steady(720, 53768000.0/720, 0, 720), peak: noHours(720)}
	line.whole = line.watts
	u := useOf(line, energyFacility{bills: billOf(72851, nil, "2026-11")}, monthOf("2026-11", 0, 720), energyRates{})
	roundUse(&u)
	if u.PUE == nil || math.Abs(*u.PUE-72851.0/53768) > 1e-6 {
		t.Errorf("%+v, want a PUE of %v", u, 72851.0/53768)
	} else if got := strconv.FormatFloat(*u.PUE, 'f', 2, 64); got != "1.35" {
		t.Errorf("with two digits the PUE is %s", got)
	}
}

// 2 kW, read in 700 of the 744 hours of January, and a bill of 2,232 kWh. The devices drew 1,400 kWh that were read. The
// bill is of the whole month, over which 2 kW are 1,488 kWh: the PUE is 2,232 / 1,488 = 1.5, and 744 kWh went elsewhere.
func TestEnergyOfABillWithGaps(t *testing.T) {
	line := &energyLine{watts: steady(744, 2000, 44, 744), peak: noHours(744)}
	line.whole = line.watts
	line.peak[100] = 2600
	u := useOf(line, energyFacility{bills: billOf(2232, nil, "2027-01")}, monthOf("2027-01", 0, 744), energyRates{})
	near(t, "the energy of the devices", &u.ITKWh, 1400)
	near(t, "the average", u.AverageW, 2000)
	near(t, "the peak", u.PeakW, 2600)
	near(t, "the PUE", u.PUE, 1.5)
	near(t, "what it divides by", &u.PUEITKWh, 1488)
	near(t, "the total", &u.TotalKWh, 2232)
	near(t, "what went elsewhere", &u.OtherKWh, 744)
	if u.Hours != 700 || u.HoursOf != 744 || u.FacilityFrom != "bill" {
		t.Errorf("%+v", u)
	}
	absent(t, "the cost without a price", u.Cost)

	// The same bill with nothing read: no PUE, and nobody can say how much of it went to devices.
	u = useOf(newEnergyLine(744), energyFacility{bills: billOf(2232, nil, "2027-01")}, monthOf("2027-01", 0, 744), energyRates{})
	absent(t, "the PUE of nothing", u.PUE)
	absent(t, "the average of nothing", u.AverageW)
	near(t, "the total", &u.TotalKWh, 2232)
	near(t, "what cannot be split", &u.UnsplitKWh, 2232)
}

// March has 743 hours where the clocks go forward: 1 kW over them is 743 kWh, and 1,114.5 kWh on the bill are 1.5 times
// as much. By 744 hours it would be 1.498.
func TestEnergyOfAMonthOf743Hours(t *testing.T) {
	line := &energyLine{watts: steady(743, 1000, 0, 743), peak: noHours(743)}
	line.whole = line.watts
	u := useOf(line, energyFacility{bills: billOf(1114.5, nil, "2027-03")}, monthOf("2027-03", 0, 743), energyRates{})
	near(t, "the energy of the devices", &u.ITKWh, 743)
	near(t, "the PUE", u.PUE, 1.5)
}

// The devices drew 2 kW from the 100th hour on, and the meters say 3 kW until the 400th: 300 hours have both, in which
// 900 kWh went in and 600 to the devices. The PUE is 1.5 by those, and not 1,200 / 1,288 by all there is of each. The
// facility took 1,200 kWh in its 400 hours; of the 344 after it is only known that the devices drew 688.
func TestEnergyOfMetersWithGaps(t *testing.T) {
	line := &energyLine{watts: steady(744, 2000, 100, 744), peak: noHours(744)}
	line.whole = line.watts
	fac := energyFacility{meters: steady(744, 3000, 0, 400)}
	u := useOf(line, fac, monthOf("2027-01", 0, 744), energyRates{})
	near(t, "the energy of the devices", &u.ITKWh, 1288)
	near(t, "the energy of the facility", u.FacilityKWh, 1200)
	near(t, "the PUE", u.PUE, 1.5)
	near(t, "what it divides", &u.PUEFacilityKWh, 900)
	near(t, "the total", &u.TotalKWh, 1888)
	near(t, "what went elsewhere", &u.OtherKWh, 400)
	if u.FacilityFrom != "meters" || u.FacilityHours != 400 || u.Hours != 644 {
		t.Errorf("%+v", u)
	}

	// With a bill as well the bill counts, and the meters are not added to it.
	fac.bills = billOf(2232, nil, "2027-01")
	if u = useOf(line, fac, monthOf("2027-01", 0, 744), energyRates{}); u.FacilityFrom != "bill" || u.FacilityHours != 0 {
		t.Errorf("%+v", u)
	}
	near(t, "the energy of the facility", u.FacilityKWh, 2232)
	near(t, "the PUE", u.PUE, 1.5)

	// A month in which no meter was read has no number for the facility, and not the number zero.
	u = useOf(line, energyFacility{meters: noHours(744)}, monthOf("2027-01", 0, 744), energyRates{})
	absent(t, "the energy of the facility", u.FacilityKWh)
	near(t, "the total", &u.TotalKWh, 1288)

	// Meters that have only a part of the devices on them: a PUE under 1 is told and not hidden, and nothing is left over.
	u = useOf(line, energyFacility{meters: steady(744, 1600, 0, 744)}, monthOf("2027-01", 0, 744), energyRates{})
	near(t, "the PUE of a part", u.PUE, 0.8)
	near(t, "what went elsewhere", &u.OtherKWh, 0)
}

// Three rooms of a site of 100 hours: A draws 1 kW and has a bill of 150 kWh, B draws 2 kW and its meter says 2.6, and of
// C, which draws 4 kW, nobody says anything. The site has a PUE of the first two alone: (150 + 260) / (100 + 200) = 1.367,
// and says so. Its total is what the two took and what the devices of C drew: 810 kWh.
func TestEnergyOfRoomsOfWhichSomeAreKnown(t *testing.T) {
	a, b, c := drawing(1, "A", steady(100, 1000, 0, 100)), drawing(2, "B", steady(100, 2000, 0, 100)), drawing(3, "C", steady(100, 4000, 0, 100))
	a.fac.bills = billOf(150, nil, "2027-01")
	b.fac.meters = steady(100, 2600, 0, 100)
	// A store room, where nothing was ever read: it is none of those that a number is missing of.
	store := drawing(4, "Store", noHours(100))
	store.from, store.to = 1, 0
	all := &energyLine{watts: steady(100, 7000, 0, 100), whole: noHours(100), peak: steady(100, 7500, 0, 100)}
	site := &energySite{id: 1, name: "Main", rooms: []*energyRoom{a, b, c, store}}
	places := energyPlaces([]*energySite{site}, all, 100, []energySpan{monthOf("2027-01", 0, 100)}, energyRates{})
	for _, p := range []*model.EnergyPlace{energyOf(places, "site", "Main"), energyOf(places, "all", "")} {
		near(t, p.Kind+": the PUE", p.PUE, 410.0/300)
		near(t, p.Kind+": the energy of the facility", p.FacilityKWh, 410)
		near(t, p.Kind+": the energy of the devices", &p.ITKWh, 700)
		near(t, p.Kind+": the total", &p.TotalKWh, 810)
		near(t, p.Kind+": what went elsewhere", &p.OtherKWh, 110)
		if p.FacilityFrom != "places" || p.Rooms != 3 || p.RoomsKnown != 2 || p.Hours != 100 {
			t.Errorf("%s: %+v", p.Kind, p.EnergyUse)
		}
	}
	// The one site drew no more at once than everything did.
	near(t, "the peak of the site", energyOf(places, "site", "Main").PeakW, 7000)
	if energyOf(places, "rest", "") != nil {
		t.Error("there is a rest of nothing")
	}

	// With a bill of its own the site goes by that, for all its rooms, and those of its rooms are in it.
	site.fac.bills = billOf(1050, nil, "2027-01")
	places = energyPlaces([]*energySite{site}, all, 100, []energySpan{monthOf("2027-01", 0, 100)}, energyRates{})
	for _, p := range []*model.EnergyPlace{energyOf(places, "site", "Main"), energyOf(places, "all", "")} {
		near(t, p.Kind+": the PUE", p.PUE, 1.5)
		near(t, p.Kind+": the total", &p.TotalKWh, 1050)
		if p.Rooms != 3 || p.RoomsKnown != 3 {
			t.Errorf("%s: %d of %d rooms", p.Kind, p.RoomsKnown, p.Rooms)
		}
	}
	near(t, "the PUE of the room", energyOf(places, "room", "A").PUE, 1.5)
}

// A closet of 100 W beside a hall of 2 kW is off for the last 40 of 100 hours. It takes nothing from the PUE of the site,
// which without those hours would be of the first sixty alone. One that nobody ever read may draw anything, and there is none.
func TestEnergyOfASiteWithAClosetThatIsOff(t *testing.T) {
	hall, closet := drawing(1, "Hall", steady(100, 2000, 0, 100)), drawing(2, "Closet", steady(100, 100, 0, 60))
	site := &energySite{id: 1, name: "Main", rooms: []*energyRoom{hall, closet}, fac: energyFacility{meters: steady(100, 3000, 0, 100)}}
	of := func() *model.EnergyPlace {
		return energyOf(energyPlaces([]*energySite{site}, nil, 100, []energySpan{monthOf("2027-01", 0, 100)}, energyRates{}), "site", "Main")
	}
	p := of()
	near(t, "the PUE", p.PUE, 300.0/206)
	near(t, "the energy", &p.ITKWh, 206)
	if p.Hours != 100 {
		t.Errorf("%d of 100 hours", p.Hours)
	}
	closet.line.watts, closet.usual = noHours(100), math.NaN()
	if p = of(); p.PUE != nil || p.Hours != 0 || p.ITKWh != 200 {
		t.Errorf("never read: %+v", p.EnergyUse)
	}
}

// B was not read for 40 of 100 hours. The energy that was read is 100 + 120 kWh; an average, and a PUE by the bill of the
// site, are of the 60 hours in which both were: 3 kW, or 300 kWh over the 100 hours, of 450 on the bill. By the energy
// that was read it would be 2.05.
func TestEnergyOfASiteWithARoomThatWasOut(t *testing.T) {
	a, b := drawing(1, "A", steady(100, 1000, 0, 100)), drawing(2, "B", steady(100, 2000, 0, 60))
	site := &energySite{id: 1, name: "Main", rooms: []*energyRoom{a, b}, fac: energyFacility{bills: billOf(450, nil, "2027-01")}}
	run := func() *model.EnergyPlace {
		return energyOf(energyPlaces([]*energySite{site}, nil, 100, []energySpan{monthOf("2027-01", 0, 100)}, energyRates{}), "site", "Main")
	}
	p := run()
	near(t, "the energy of the devices", &p.ITKWh, 220)
	near(t, "the average", p.AverageW, 3000)
	near(t, "the PUE", p.PUE, 1.5)
	if p.Hours != 60 || p.HoursOf != 100 {
		t.Errorf("%d of %d hours", p.Hours, p.HoursOf)
	}
	// Emptied after 60 hours, and not out: then the hours after it have all there is.
	b.to = 59
	p = run()
	near(t, "the average of a site with a room that was given up", p.AverageW, 2200)
	if p.Hours != 100 {
		t.Errorf("%d hours", p.Hours)
	}
}

// Everything drew 5 kW, 3 of it in the one room and 2 in devices that stand in none. While nobody says what the facility
// took they are a part of the total. With a bill of the site they are not added to it: they may well be on it.
func TestEnergyOfWhatStandsInNoRoom(t *testing.T) {
	room := drawing(1, "A", steady(100, 3000, 0, 100))
	all := func() *energyLine {
		return &energyLine{watts: steady(100, 5000, 0, 100), whole: noHours(100), peak: noHours(100)}
	}
	site := &energySite{id: 1, name: "Main", rooms: []*energyRoom{room}}
	spans := []energySpan{monthOf("2027-01", 0, 100)}
	places := energyPlaces([]*energySite{site}, all(), 100, spans, energyRates{})
	near(t, "the rest", &energyOf(places, "rest", "").ITKWh, 200)
	near(t, "everything", &energyOf(places, "all", "").TotalKWh, 500)
	near(t, "the average of everything", energyOf(places, "all", "").AverageW, 5000)

	site.fac.bills = billOf(450, nil, "2027-01")
	places = energyPlaces([]*energySite{site}, all(), 100, spans, energyRates{})
	near(t, "everything with a bill", &energyOf(places, "all", "").TotalKWh, 450)
	near(t, "the devices of everything", &energyOf(places, "all", "").ITKWh, 500)
	near(t, "the PUE of everything", energyOf(places, "all", "").PUE, 1.5)

	// Nothing but such devices: they are everything.
	places = energyPlaces(nil, all(), 100, spans, energyRates{})
	if p := energyOf(places, "all", ""); p.Hours != 100 || p.Rooms != 0 {
		t.Errorf("%+v", p.EnergyUse)
	}
}

// What a bill says that it cost is what it cost. The price of the settings is for the rest, and where neither says
// anything the sum tells that it is of a part.
func TestEnergyCostAndCarbon(t *testing.T) {
	price, co2, cost := 0.2, 400.0, 99.0
	a, b := drawing(1, "A", steady(100, 1000, 0, 100)), drawing(2, "B", steady(100, 2000, 0, 100))
	a.fac.bills = billOf(150, &cost, "2027-01")
	sites := []*energySite{{id: 1, name: "Main", rooms: []*energyRoom{a, b}}}
	spans := []energySpan{monthOf("2027-01", 0, 100)}
	places := energyPlaces(sites, nil, 100, spans, energyRates{price: &price, co2: &co2})
	near(t, "the cost of the room with a bill", energyOf(places, "room", "A").Cost, 99)
	near(t, "the cost of the other", energyOf(places, "room", "B").Cost, 40)
	near(t, "the cost of all", energyOf(places, "all", "").Cost, 139)
	near(t, "the carbon dioxide of all", energyOf(places, "all", "").CO2KG, 350*0.4)
	if energyOf(places, "all", "").CostPartly {
		t.Error("the whole cost is said to be of a part")
	}
	places = energyPlaces(sites, nil, 100, spans, energyRates{})
	near(t, "the cost of all without a price", energyOf(places, "all", "").Cost, 99)
	absent(t, "the cost of the other without a price", energyOf(places, "room", "B").Cost)
	absent(t, "the carbon dioxide without a number for it", energyOf(places, "all", "").CO2KG)
	if !energyOf(places, "all", "").CostPartly || !energyOf(places, "all", "").Months[0].CostPartly {
		t.Error("a cost of a part is not said to be one")
	}
}

// January of 100 hours at 1 kW with a bill of 150 kWh, February of 50 hours at 4 kW without one, and March of 100 hours at
// 1 kW with one of 120: the two with a bill have 270 kWh for 200, a PUE of 1.35, and February changes nothing of it. The
// average is over the hours, 400 kWh in 250, and not over the months.
func TestEnergyOverMonths(t *testing.T) {
	watts := steady(250, 1000, 0, 250)
	for h := 100; h < 150; h++ {
		watts[h] = 4000
	}
	room := drawing(1, "A", watts)
	room.fac.bills = billOf(150, nil, "2027-01")
	room.fac.bills["2027-03"] = &model.EnergyBill{Month: "2027-03", KWh: 120}
	spans := []energySpan{monthOf("2027-01", 0, 100), monthOf("2027-02", 100, 50), monthOf("2027-03", 150, 100)}
	places := energyPlaces([]*energySite{{id: 1, name: "Main", rooms: []*energyRoom{room}}}, nil, 250, spans, energyRates{})
	for _, p := range places {
		near(t, p.Kind+": the PUE", p.PUE, 1.35)
		near(t, p.Kind+": the energy of the devices", &p.ITKWh, 400)
		near(t, p.Kind+": the average", p.AverageW, 1600)
		near(t, p.Kind+": the total", &p.TotalKWh, 470)
		if p.MonthsKnown != 2 || p.Hours != 250 || len(p.Months) != 3 {
			t.Errorf("%s: %+v", p.Kind, p)
		}
	}
	absent(t, "the PUE of February", places[0].Months[1].PUE)
	// A site with a bill in one month and its rooms' in another says that it is not the same in both.
	site := &energySite{id: 1, name: "Main", rooms: []*energyRoom{room}, fac: energyFacility{bills: billOf(300, nil, "2027-02")}}
	places = energyPlaces([]*energySite{site}, nil, 250, spans, energyRates{})
	if p := energyOf(places, "site", "Main"); p.FacilityFrom != "mixed" || p.MonthsKnown != 3 {
		t.Errorf("%+v", p.EnergyUse)
	}
	near(t, "the PUE of the three", energyOf(places, "site", "Main").PUE, 570.0/400)
}
