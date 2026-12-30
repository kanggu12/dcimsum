package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// readFor keeps a reading of a device over SNMP or by its BMC in the middle of each hour from one up to another.
func readFor(t *testing.T, s *Store, id int64, source string, from, to int64, facts map[string]any) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		for h := from; h < to; h++ {
			if err := s.AddSamples(context.Background(), tx, id, source, model.Millis(h*hourMS+30*60_000), metrics.From(facts)); err != nil {
				return err
			}
		}
		way := map[string]string{"snmp": "snmp", "bmc": "bmc"}[source]
		_, err := tx.Exec("INSERT INTO device_now (device_id, "+way+"_ok, "+way+"_seen_at) VALUES (?, 1, ?) ON CONFLICT (device_id) DO UPDATE SET "+way+"_ok = 1, "+way+"_seen_at = excluded."+way+"_seen_at", id, model.Now())
		return err
	})
}

// chosen makes some devices the meters of a place.
func chosen(t *testing.T, s *Store, of model.EnergyOf, since string, devices ...int64) (after []model.EnergyMeter) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) (err error) {
		_, _, after, err = s.SetEnergyMeters(context.Background(), tx, &model.EnergyMetersInput{EnergyOf: of, Devices: append([]int64{}, devices...), Since: since})
		return err
	})
	return after
}

// refusedAs is the code of the error that a choice of meters or a bill is refused with.
func refusedAs(s *Store, ctx context.Context, fn func(tx *sql.Tx) error) string {
	err := s.Write(ctx, fn)
	var fe *FieldError
	var ve *VersionError
	var pe *PlaceError
	switch {
	case errors.As(err, &fe):
		return fe.Code + " " + fe.Field
	case errors.As(err, &ve):
		return "version"
	case errors.As(err, &pe):
		return "place"
	case errors.Is(err, ErrNotFound):
		return "not found"
	case err != nil:
		return err.Error()
	}
	return ""
}

// rolled does what the program does every few minutes until there is nothing left to do.
func rolled(t *testing.T, s *Store, now model.Millis) {
	t.Helper()
	roll(t, s, now)
	if err := s.RollEnergy(context.Background(), now.Time()); err != nil {
		t.Fatal(err)
	}
}

// energyWorld is a site with a room, a server that draws 2 kW and a meter that says 3 kW, over the last 40 days.
type energyWorld struct {
	site, room, rack, server, meter int64
	now                             model.Millis
	// first is the hour of the first reading.
	first int64
}

func newEnergyWorld(t *testing.T, s *Store) *energyWorld {
	t.Helper()
	w := &energyWorld{now: model.Now()/hourMS*hourMS + 30*60_000}
	w.site, w.room, w.rack = fixture(t, s)
	w.server = placed(t, s, "server-1", "server", w.rack, 1)
	w.meter = placed(t, s, "main-meter", "sensor", 0, 0)
	w.first = int64(w.now)/hourMS - 40*24
	readFor(t, s, w.server, "bmc", w.first, int64(w.now)/hourMS, map[string]any{"bmc.power_watts": 2000.0})
	readFor(t, s, w.meter, "snmp", w.first, int64(w.now)/hourMS, map[string]any{"pdu.power_watts": 3000.0})
	return w
}

// report is the report of the months of the last 40 days.
func (w *energyWorld) report(t *testing.T, s *Store, ctx context.Context) *model.EnergyReport {
	t.Helper()
	r, err := s.EnergyReport(ctx, s.Read(), time.UnixMilli(w.first*hourMS).UTC(), w.now.Time(), w.now.Time().Add(10*time.Minute), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A report is the same whether its hours are kept already or are added up of the readings, and it stays the same after the
// readings are let go of.
func TestEnergyReportOutlivesTheReadings(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	chosen(t, s, model.EnergyOf{SiteID: &w.site}, "", w.meter)
	before := w.report(t, s, ctx)
	site := energyOf(before.Places, "site", "Main")
	near(t, "the energy of the devices", &site.ITKWh, 40*24*2)
	near(t, "the energy of the facility", site.FacilityKWh, 40*24*3)
	near(t, "the PUE", site.PUE, 1.5)
	if site.Hours != 40*24 || site.Meters != 1 || before.Zone != "UTC" {
		t.Errorf("%+v in %s", site, before.Zone)
	}
	rolled(t, s, w.now)
	if after := w.report(t, s, ctx); text(t, after) != text(t, before) {
		t.Errorf("added up:\n%s\nwas\n%s", text(t, after), text(t, before))
	}
	// The hours of the graphs are kept for a week here, and those of the energy for a year.
	if err := s.PruneSamples(ctx, w.now-24*hourMS, w.now-7*24*hourMS, w.now-365*24*hourMS); err != nil {
		t.Fatal(err)
	}
	var left int64
	s.Read().QueryRow("SELECT min(hour) FROM sample_hours").Scan(&left)
	if left < int64(w.now)/hourMS-7*24 {
		t.Fatalf("the hours of the devices go back to %d", left)
	}
	if after := w.report(t, s, ctx); text(t, after) != text(t, before) {
		t.Errorf("after the readings were let go of:\n%s\nwas\n%s", text(t, after), text(t, before))
	}
	// The example comes, and with it hours of the past: what is there to add up again is, and the rest stays.
	other := placed(t, s, "example-1", "server", 0, 0)
	write(t, s, func(tx *sql.Tx) error {
		return s.FillSamples(ctx, tx, other, "bmc", w.now, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
			yield(w.now-2*24*hourMS, powered(100, 20))
		})
	})
	rolled(t, s, w.now)
	if p := energyOf(w.report(t, s, ctx).Places, "site", "Main"); p.ITKWh != site.ITKWh || p.Hours != site.Hours {
		t.Errorf("after the example came: %+v", p.EnergyUse)
	}
	// And goes, with all it drew.
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM devices WHERE id = ?", other); err != nil {
			return err
		}
		return s.ClearExampleItems(ctx, tx)
	})
	rolled(t, s, w.now)
	if after := w.report(t, s, ctx); text(t, after) != text(t, before) {
		t.Errorf("after the example went:\n%s\nwas\n%s", text(t, after), text(t, before))
	}
	// A year on everything of it is gone, and with it the meters that had counted then alone.
	chosen(t, s, model.EnergyOf{SiteID: &w.site}, "now")
	if err := s.PruneSamples(ctx, w.now+24*hourMS, w.now+24*hourMS, w.now+24*hourMS); err != nil {
		t.Fatal(err)
	}
	var hours, meters int
	s.Read().QueryRow("SELECT count(*) FROM energy_hours").Scan(&hours)
	s.Read().QueryRow("SELECT count(*) FROM energy_meters").Scan(&meters)
	if hours != 0 || meters != 0 {
		t.Errorf("%d hours and %d meters are left", hours, meters)
	}
}

// The weeks before are filled in of a meter whose hours are kept already, as the demo does while its pages are looked at:
// they count as well.
func TestEnergyMeterFilledIn(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	chosen(t, s, model.EnergyOf{SiteID: &w.site}, "", w.meter)
	rolled(t, s, w.now)
	write(t, s, func(tx *sql.Tx) error {
		return s.FillSamples(ctx, tx, w.meter, "snmp", w.now, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
			for h := w.first - 10*24; h < w.first; h++ {
				if !yield(model.Millis(h*hourMS+30*60_000), metrics.From(map[string]any{"pdu.power_watts": 3000.0})) {
					return
				}
			}
		})
	})
	w.first -= 10 * 24
	// Before they are kept, and after.
	near(t, "the energy with the weeks before", energyOf(w.report(t, s, ctx).Places, "site", "Main").FacilityKWh, 50*24*3)
	rolled(t, s, w.now)
	near(t, "the energy that is kept", energyOf(w.report(t, s, ctx).Places, "site", "Main").FacilityKWh, 50*24*3)
}

// The meter of a site is replaced: the hours until then stay those of the old one, also when it is deleted.
func TestEnergyMetersReplaced(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	of := model.EnergyOf{SiteID: &w.site}
	if list := chosen(t, s, of, "", w.meter); len(list) != 1 || list[0].From != nil || list[0].Reads != "power" || list[0].Watts == nil || *list[0].Watts != 3000 {
		t.Errorf("%s", text(t, list))
	}
	before := w.report(t, s, ctx)
	rolled(t, s, w.now)
	// A UPS, which says what it takes in from this hour on.
	ups := placed(t, s, "ups-new", "ups", 0, 0)
	hour := int64(model.Now()) / hourMS
	readFor(t, s, ups, "snmp", hour, hour+1, map[string]any{"ups.output_watts": 3000.0, "ups.input_watts": 3200.0})
	list := chosen(t, s, of, "", ups)
	if len(list) != 2 || list[0].Name != "main-meter" || list[0].Until == nil || int64(*list[0].Until) != hour*hourMS || list[1].From == nil || int64(*list[1].From) != hour*hourMS || list[1].Reads != "input" || *list[1].Watts != 3200 {
		t.Errorf("%s", text(t, list))
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, w.meter, 1, false) })
	if after := w.report(t, s, ctx); text(t, after) != text(t, before) {
		t.Errorf("after it was replaced:\n%s\nwas\n%s", text(t, after), text(t, before))
	}
	if list, err := s.ListEnergyMeters(ctx, s.Read(), of); err != nil || len(list) != 2 || list[0].DeviceID != nil || list[0].Name != "main-meter" {
		t.Errorf("%s %v", text(t, list), err)
	}
	// Two hours on the new one counts, by what it takes in and not by what it gives.
	readFor(t, s, ups, "snmp", hour+1, hour+2, map[string]any{"ups.output_watts": 3000.0, "ups.input_watts": 3200.0})
	later := *w
	later.now += 2 * hourMS
	var was, is float64
	for _, m := range energyOf(before.Places, "site", "Main").Months {
		if m.FacilityKWh != nil {
			was += *m.FacilityKWh
		}
	}
	is = *energyOf(later.report(t, s, ctx).Places, "site", "Main").FacilityKWh
	near(t, "the energy since", ptr(is-was), 6.4)
	// The wrong one was picked: for all hours is as if it had never been there.
	if list := chosen(t, s, of, "always", ups); len(list) != 1 || list[0].From != nil {
		t.Errorf("%s", text(t, list))
	}
	p := energyOf(w.report(t, s, ctx).Places, "site", "Main")
	absent(t, "the energy before the UPS was there", p.FacilityKWh)
	// Without any.
	if list := chosen(t, s, of, "always"); len(list) != 0 {
		t.Errorf("%s", text(t, list))
	}
}

// A meter that is not read for an hour leaves the place without a number for it: the others alone would be less than was
// taken. What a gateway hands over later is counted when it comes.
func TestEnergyMetersTogether(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	second := placed(t, s, "second-meter", "sensor", 0, 0)
	last := int64(w.now) / hourMS
	readFor(t, s, second, "snmp", w.first, last-10, map[string]any{"pdu.power_watts": 1000.0})
	chosen(t, s, model.EnergyOf{RoomID: &w.room}, "", w.meter, second)
	rolled(t, s, w.now)
	p := energyOf(w.report(t, s, ctx).Places, "room", "Hall A")
	if p.FacilityHours != 40*24-10 || p.Meters != 2 {
		t.Errorf("%+v", p)
	}
	near(t, "the energy of both", p.FacilityKWh, (40*24-10)*4)
	near(t, "the PUE", p.PUE, 2)
	near(t, "the total", &p.TotalKWh, (40*24-10)*4+10*2)
	// Ten hours come in late.
	readFor(t, s, second, "snmp", last-10, last, map[string]any{"pdu.power_watts": 1000.0})
	write(t, s, func(tx *sql.Tx) error { return s.reopenHours(ctx, tx, last-10) })
	p = energyOf(w.report(t, s, ctx).Places, "room", "Hall A")
	near(t, "the energy with what came late", p.FacilityKWh, 40*24*4)
	rolled(t, s, w.now)
	if q := energyOf(w.report(t, s, ctx).Places, "room", "Hall A"); text(t, q) != text(t, p) {
		t.Errorf("%s\nwas\n%s", text(t, q), text(t, p))
	}
}

// A device that would have a power count twice, or that says none, is no meter.
func TestEnergyMetersRefused(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	var site, room2 int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if site, err = s.CreateSite(ctx, tx, &model.SiteInput{Name: "Second"}); err != nil {
			return err
		}
		room2, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 12000, DepthMM: 9000, TileMM: 600})
		return err
	})
	ups, rackUPS := placed(t, s, "ups-a", "ups", 0, 0), placed(t, s, "ups-rack", "ups", 0, 0)
	hour := int64(model.Now()) / hourMS
	for _, id := range []int64{ups, rackUPS} {
		readFor(t, s, id, "snmp", hour, hour+1, map[string]any{"ups.output_watts": 3000.0})
	}
	for _, id := range []int64{f.pduA, f.pduB} {
		readFor(t, s, id, "snmp", hour, hour+1, map[string]any{"pdu.power_watts": 1000.0})
	}
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE power_sources SET device_id = ? WHERE id = ?", ups, f.srcA)
		return err
	})
	try := func(ctx context.Context, of model.EnergyOf, was *[]int64, devices ...int64) string {
		return refusedAs(s, ctx, func(tx *sql.Tx) error {
			_, _, _, err := s.SetEnergyMeters(ctx, tx, &model.EnergyMetersInput{EnergyOf: of, Devices: append([]int64{}, devices...), Was: was})
			return err
		})
	}
	hallA, hallB := model.EnergyOf{RoomID: &f.room}, model.EnergyOf{RoomID: &room2}
	for _, c := range []struct {
		name    string
		of      model.EnergyOf
		was     *[]int64
		devices []int64
		want    string
	}{
		{"a server that says nothing over SNMP", hallA, nil, []int64{f.both1}, "no_power devices[0]"},
		{"a device that is not there", hallA, nil, []int64{99999}, "not_found devices[0]"},
		{"a PDU behind the UPS beside it", hallA, nil, []int64{ups, f.pduA}, "nested devices[1]"},
		{"neither a site nor a room", model.EnergyOf{}, nil, []int64{ups}, "invalid site_id"},
		{"a site and a room at once", model.EnergyOf{SiteID: &site, RoomID: &room2}, nil, []int64{ups}, "invalid site_id"},
		{"a room that is not there", model.EnergyOf{RoomID: ptr(int64(99999))}, nil, []int64{ups}, "not_found room_id"},
		{"a PDU of the other UPS", hallA, nil, []int64{ups, f.pduB}, ""},
		{"the same device for another room", hallB, nil, []int64{ups}, "taken devices[0]"},
		{"chosen from what was there before", hallA, &[]int64{}, []int64{ups}, "changed devices"},
		{"chosen from what is there", hallA, &[]int64{f.pduB, ups}, []int64{ups}, ""},
	} {
		if got := try(ctx, c.of, c.was, c.devices...); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// One UPS plugged into another: either has the other in its own, whichever end is which.
	plugIn(t, s, rackUPS, "input", ups, "1")
	if got := try(ctx, hallA, nil, ups, rackUPS); got != "nested devices[0]" && got != "nested devices[1]" {
		t.Errorf("a UPS behind a UPS: %q", got)
	}
	// The site of the room may have the meter of the room: one of the two counts.
	var main int64
	s.Read().QueryRow("SELECT site_id FROM rooms WHERE id = ?", f.room).Scan(&main)
	if got := try(ctx, model.EnergyOf{SiteID: &main}, nil, ups); got != "" {
		t.Errorf("the meter of a room for its site: %q", got)
	}
	// Somebody of the other site.
	other := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Site: site, Role: "operator"}, {Room: f.room, Role: "viewer"}}})
	if got := try(other, hallA, nil); got != "place" {
		t.Errorf("an operator elsewhere: %q", got)
	}
	if got := try(other, model.EnergyOf{SiteID: &main}, nil); got != "place" {
		t.Errorf("an operator elsewhere for the site: %q", got)
	}
	if got := try(other, hallB, nil, f.both1); got != "no_power devices[0]" {
		t.Errorf("an operator of the room: %q", got)
	}
}

// A year of bills goes in at once: what is there is written over, what is empty is taken away, and what cannot be is
// refused with the row it is in.
func TestEnergyBills(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, _ := fixture(t, s)
	of := model.EnergyOf{SiteID: &site}
	set := func(of model.EnergyOf, bills ...model.EnergyBillInput) (before, after []model.EnergyBill, refused string) {
		refused = refusedAs(s, ctx, func(tx *sql.Tx) (err error) {
			var name string
			if name, before, after, err = s.SetEnergyBills(ctx, tx, of, bills); err == nil && name != "Main" && name != "Hall A" {
				t.Errorf("of %q", name)
			}
			return err
		})
		return before, after, refused
	}
	kwh := func(v float64) *float64 { return &v }
	before, after, refused := set(of, model.EnergyBillInput{Month: "2025-01", KWh: kwh(1000), Cost: kwh(200), Note: "Invoice 17"}, model.EnergyBillInput{Month: "2025-02", KWh: kwh(900)}, model.EnergyBillInput{Month: "2025-03"})
	if refused != "" || len(before) != 0 || len(after) != 2 || after[0].Month != "2025-01" || *after[0].Cost != 200 || after[0].Note != "Invoice 17" || after[1].Cost != nil || after[0].Version != 1 {
		t.Fatalf("%s %s %q", text(t, before), text(t, after), refused)
	}
	// The room beside it has its own.
	if _, _, refused := set(model.EnergyOf{RoomID: &room}, model.EnergyBillInput{Month: "2025-01", KWh: kwh(300)}); refused != "" {
		t.Error(refused)
	}
	before, after, refused = set(of, model.EnergyBillInput{Month: "2025-01", KWh: kwh(1100), Version: ptr(int64(1))}, model.EnergyBillInput{Month: "2025-02", KWh: kwh(0)})
	if refused != "" || len(before) != 2 || len(after) != 1 || after[0].KWh != 1100 || after[0].Cost != nil || after[0].Version != 2 {
		t.Errorf("%s %s %q", text(t, before), text(t, after), refused)
	}
	next := time.Now().UTC().AddDate(0, 1, 5).Format("2006-01")
	for _, c := range []struct {
		name  string
		bills []model.EnergyBillInput
		want  string
	}{
		{"one that somebody else has written since", []model.EnergyBillInput{{Month: "2025-01", KWh: kwh(1), Version: ptr(int64(1))}}, "version"},
		{"one that is there and was not", []model.EnergyBillInput{{Month: "2025-01", KWh: kwh(1), Version: ptr(int64(0))}}, "version"},
		{"one that is gone", []model.EnergyBillInput{{Month: "2025-02", KWh: kwh(1), Version: ptr(int64(1))}}, "changed bills[0].month"},
		{"a month that has not begun", []model.EnergyBillInput{{Month: "2025-05", KWh: kwh(1)}, {Month: next, KWh: kwh(1)}}, "out_of_range bills[1].month"},
		{"a month twice", []model.EnergyBillInput{{Month: "2025-05", KWh: kwh(1)}, {Month: "2025-05", KWh: kwh(2)}}, "duplicate bills[1].month"},
		{"a cost of nothing", []model.EnergyBillInput{{Month: "2025-05", Cost: kwh(1)}}, "required bills[0].kwh"},
	} {
		if _, _, got := set(of, c.bills...); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// None of a list with a fault was written.
	if list, err := s.ListEnergyBills(ctx, s.Read(), of); err != nil || len(list) != 1 {
		t.Errorf("%s %v", text(t, list), err)
	}
	if list, err := s.ListEnergyBills(ctx, s.Read(), model.EnergyOf{}); err != nil || len(list) != 2 {
		t.Errorf("%s %v", text(t, list), err)
	}
}

// A person with one room has that room and what is said of it, and nothing of the site: neither its meter nor its bill, nor
// that there is something beside.
func TestEnergyOfAPersonWithARoom(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	var room2, rack2 int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if room2, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: w.site, Name: "Hall B", WidthMM: 12000, DepthMM: 9000, TileMM: 600}); err != nil {
			return err
		}
		rack2, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room2, Name: "B01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		return err
	})
	server2 := placed(t, s, "server-2", "server", rack2, 1)
	readFor(t, s, server2, "bmc", int64(w.now)/hourMS-10, int64(w.now)/hourMS, map[string]any{"bmc.power_watts": 1000.0})
	chosen(t, s, model.EnergyOf{SiteID: &w.site}, "", w.meter)
	kwh := 100.0
	month := time.UnixMilli(int64(w.now)).UTC().Format("2006-01")
	write(t, s, func(tx *sql.Tx) error {
		_, _, _, err := s.SetEnergyBills(ctx, tx, model.EnergyOf{RoomID: &room2}, []model.EnergyBillInput{{Month: month, KWh: &kwh}})
		return err
	})
	rolled(t, s, w.now)
	narrow := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: room2, Role: "viewer"}}})
	r := w.report(t, s, narrow)
	if len(r.Places) != 2 || r.Places[0].Kind != "all" || r.Places[1].Kind != "room" || r.Places[1].RoomName != "Hall B" {
		t.Fatalf("%s", text(t, r))
	}
	near(t, "the energy of what they see", &r.Places[0].ITKWh, 10)
	near(t, "the bill of their room", r.Places[0].FacilityKWh, 100)
	if list, err := s.ListEnergyMeters(narrow, s.Read(), model.EnergyOf{}); err != nil || len(list) != 0 {
		t.Errorf("the meters: %s %v", text(t, list), err)
	}
	if list, err := s.ListEnergyBills(narrow, s.Read(), model.EnergyOf{}); err != nil || len(list) != 1 {
		t.Errorf("the bills: %s %v", text(t, list), err)
	}
	if list, err := s.ListMeterDevices(narrow, s.Read()); err != nil || len(list) != 0 {
		t.Errorf("the devices: %s %v", text(t, list), err)
	}
	// With the site they have the room beside as well. The meter stands in no rack, which is no place of theirs: they are
	// told that there is one, and not which device it is.
	whole := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Site: w.site, Role: "operator"}}})
	if r := w.report(t, s, whole); len(r.Places) != 4 || r.Places[1].Kind != "site" || r.Places[1].Meters != 1 {
		t.Errorf("%s", text(t, r))
	}
	list, err := s.ListEnergyMeters(whole, s.Read(), model.EnergyOf{SiteID: &w.site})
	if err != nil || len(list) != 1 || list[0].DeviceID != nil || list[0].Name != "main-meter" {
		t.Errorf("%s %v", text(t, list), err)
	}
	// What they do not see they do not take away.
	if got := refusedAs(s, whole, func(tx *sql.Tx) error {
		_, _, after, err := s.SetEnergyMeters(whole, tx, &model.EnergyMetersInput{EnergyOf: model.EnergyOf{SiteID: &w.site}, Devices: []int64{}})
		if err == nil && (len(after) != 1 || after[0].Until != nil) {
			t.Errorf("%s", text(t, after))
		}
		return err
	}); got != "" {
		t.Error(got)
	}
	// A device of their room that is a meter elsewhere is refused, without the name of the place that they do not see.
	power := placed(t, s, "room-meter", "sensor", rack2, 5)
	readFor(t, s, power, "snmp", int64(w.now)/hourMS-2, int64(w.now)/hourMS, map[string]any{"pdu.power_watts": 900.0})
	chosen(t, s, model.EnergyOf{RoomID: &w.room}, "", power)
	mine := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: room2, Role: "operator"}}})
	err = s.Write(mine, func(tx *sql.Tx) error {
		_, _, _, err := s.SetEnergyMeters(mine, tx, &model.EnergyMetersInput{EnergyOf: model.EnergyOf{RoomID: &room2}, Devices: []int64{power}})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" || fe.Field != "devices[0]" || !strings.Contains(fe.Detail, "another room") {
		t.Errorf("%v", err)
	}
}

// annex is another room of a site with a rack in it.
func annex(t *testing.T, s *Store, site int64, name string) (room, rack int64) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) (err error) {
		if room, err = s.CreateRoom(context.Background(), tx, &model.RoomInput{SiteID: site, Name: name, WidthMM: 12000, DepthMM: 9000, TileMM: 600}); err != nil {
			return err
		}
		rack, err = s.CreateRack(context.Background(), tx, &model.RackInput{RoomID: room, Name: "R-" + name, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		return err
	})
	return room, rack
}

// One of two meters is taken out and deleted ten days before now. What the facility took goes on by the other, and the
// month before has the two as it had.
func TestEnergyMeterDeleted(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	of := model.EnergyOf{SiteID: &w.site}
	second, last := placed(t, s, "second-meter", "sensor", 0, 0), int64(w.now)/hourMS
	readFor(t, s, second, "snmp", w.first, last-10*24, map[string]any{"pdu.power_watts": 1000.0})
	chosen(t, s, of, "", w.meter, second)
	near(t, "the energy while it is there and silent", energyOf(w.report(t, s, ctx).Places, "site", "Main").FacilityKWh, 30*24*4)
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, second, 1, false) })
	for _, when := range []string{"before", "after"} {
		near(t, "the energy "+when+" the hours are kept", energyOf(w.report(t, s, ctx).Places, "site", "Main").FacilityKWh, 30*24*4+10*24*3)
		rolled(t, s, w.now)
	}
	list, err := s.ListEnergyMeters(ctx, s.Read(), of)
	if err != nil || len(list) != 2 || list[0].Until != nil || list[1].Name != "second-meter" || list[1].Until == nil || int64(*list[1].Until)/hourMS != last-10*24 {
		t.Errorf("%s %v", text(t, list), err)
	}
	// One that never said anything leaves nothing behind.
	silent := placed(t, s, "silent-meter", "sensor", 0, 0)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("INSERT INTO energy_meters (site_id, device_id, name, version, created_at, updated_at) VALUES (?, ?, 'silent-meter', 1, 0, 0)", w.site, silent); err != nil {
			return err
		}
		return s.DeleteDevice(ctx, tx, silent, 1, false)
	})
	if list, err := s.ListEnergyMeters(ctx, s.Read(), of); err != nil || len(list) != 2 {
		t.Errorf("%s %v", text(t, list), err)
	}
}

// The one server of a closet is off and still on record. Its site keeps the energy that was read and its PUE.
func TestEnergyOfAClosetThatWasTurnedOff(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	_, rack := annex(t, s, w.site, "Lab")
	small, last := placed(t, s, "lab-1", "server", rack, 1), int64(w.now)/hourMS
	readFor(t, s, small, "bmc", w.first, last-20*24, map[string]any{"bmc.power_watts": 100.0})
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE device_now SET power_from = 'bmc' WHERE device_id IN (?, ?)", small, w.server)
		return err
	})
	chosen(t, s, model.EnergyOf{SiteID: &w.site}, "", w.meter)
	before := w.report(t, s, ctx)
	p := energyOf(before.Places, "site", "Main")
	near(t, "the energy", &p.ITKWh, 40*24*2+20*24*0.1)
	if p.PUE == nil || math.Abs(*p.PUE-1.48) > 0.03 || p.Hours != 40*24 {
		t.Errorf("%+v", p.EnergyUse)
	}
	rolled(t, s, w.now)
	if after := w.report(t, s, ctx); text(t, after) != text(t, before) {
		t.Errorf("kept:\n%s\nwas\n%s", text(t, after), text(t, before))
	}
	// A month is the same whichever months it is asked for with.
	n := w.now.Time().UTC()
	alone, err := s.EnergyReport(ctx, s.Read(), n, n, n.Add(10*time.Minute), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, b := energyOf(alone.Places, "site", "Main").Months[0], p.Months[len(p.Months)-1]
	if text(t, a) != text(t, b) {
		t.Errorf("alone %s\nwith others %s", text(t, a), text(t, b))
	}
}

// The UPS of the power room feeds the PDU of the hall. As the meters of the two rooms the site would have its power twice.
func TestEnergyMetersThatFeedEachOtherAcrossRooms(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	f := newChainFixture(t, s)
	var site int64
	if err := s.Read().QueryRow("SELECT site_id FROM rooms WHERE id = ?", f.room).Scan(&site); err != nil {
		t.Fatal(err)
	}
	power, _ := annex(t, s, site, "Power")
	ups, h := placed(t, s, "ups-a", "ups", 0, 0), int64(model.Now())/hourMS
	readFor(t, s, ups, "snmp", h-3, h, map[string]any{"ups.input_watts": 3000.0})
	readFor(t, s, f.pduA, "snmp", h-3, h, map[string]any{"pdu.power_watts": 1000.0})
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE power_sources SET device_id = ? WHERE id = ?", ups, f.srcA)
		return err
	})
	set := func(of model.EnergyOf, device int64) string {
		return refusedAs(s, ctx, func(tx *sql.Tx) error {
			_, _, _, err := s.SetEnergyMeters(ctx, tx, &model.EnergyMetersInput{EnergyOf: of, Devices: []int64{device}})
			return err
		})
	}
	if got := set(model.EnergyOf{RoomID: &f.room}, f.pduA); got != "" {
		t.Fatal(got)
	}
	if got := set(model.EnergyOf{RoomID: &power}, ups); !strings.HasPrefix(got, "nested devices[0]") {
		t.Errorf("the UPS above a meter of another room: %q", got)
	}
	// The site has either its own or those of its rooms.
	if got := set(model.EnergyOf{SiteID: &site}, ups); got != "" {
		t.Errorf("the UPS as the meter of the site: %q", got)
	}
	// And from below.
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM energy_meters"); return err })
	if got := set(model.EnergyOf{RoomID: &power}, ups); got != "" {
		t.Fatal(got)
	}
	if got := set(model.EnergyOf{RoomID: &f.room}, f.pduA); !strings.HasPrefix(got, "nested devices[0]") {
		t.Errorf("a PDU under a meter of another room: %q", got)
	}
}

// A server is taken out and deleted, and then the example goes. The months before stay as they were reported.
func TestEnergyKeepsWhatADeletedServerDrew(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	w := newEnergyWorld(t, s)
	old, last := placed(t, s, "old-1", "server", w.rack, 5), int64(w.now)/hourMS
	readFor(t, s, old, "bmc", w.first, last-10*24, map[string]any{"bmc.power_watts": 1000.0})
	_, theirs := annex(t, s, w.site, "Example")
	made := placed(t, s, "example-1", "server", theirs, 1)
	write(t, s, func(tx *sql.Tx) error {
		return s.FillSamples(ctx, tx, made, "bmc", w.now, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
			for h := model.Millis(30 * 24); h > 0 && yield(w.now-h*hourMS, powered(100, 20)); h-- {
			}
		})
	})
	rolled(t, s, w.now)
	write(t, s, func(tx *sql.Tx) error { return s.DeleteDevice(ctx, tx, old, 1, false) })
	of := func(kind string) *float64 {
		return &energyOf(w.report(t, s, ctx).Places, kind, map[string]string{"site": "Main"}[kind]).ITKWh
	}
	near(t, "the energy with the example", of("all"), 40*24*2+30*24*1+30*24*0.1)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM devices WHERE id = ?", made); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM racks WHERE id = ?", theirs); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM rooms WHERE name = 'Example'"); err != nil {
			return err
		}
		return s.ClearExampleItems(ctx, tx)
	})
	rolled(t, s, w.now)
	for _, kind := range []string{"all", "site"} {
		near(t, "the energy after it, "+kind, of(kind), 40*24*2+30*24*1)
	}
	if p := energyOf(w.report(t, s, ctx).Places, "rest", ""); p != nil {
		t.Errorf("a rest of %+v", p.EnergyUse)
	}
}
