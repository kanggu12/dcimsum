package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
)

// lifeIssue is the open issue of a code a device has, or nil.
func lifeIssue(t *testing.T, s *Store, id int64, code string) *model.DeviceIssue {
	t.Helper()
	for _, i := range get(t, s, id).Issues {
		if i.Code == code {
			return &i
		}
	}
	return nil
}

// keepModel keeps the days of a model and gives its id.
func keepModel(t *testing.T, s *Store, maker, name string, sale, support *string) int64 {
	t.Helper()
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateStoredModel(context.Background(), tx, &model.DeviceModelInput{Manufacturer: maker, Model: name, EndOfSale: sale, EndOfSupport: support})
		return
	})
	return id
}

// A warranty is an issue from the days of the settings before its last day to that day, and not
// for a device that is not in use; a model's support is one from the day after its last day.
func TestLifeIssues(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	today, err := s.Today(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ends := func(n int) func(in *model.DeviceInput) {
		return func(in *model.DeviceInput) { in.WarrantyEnds = ptr(dayAfter(today, n)) }
	}
	soon := add(t, s, "soon", "server", ends(10))
	last := add(t, s, "last-day", "server", ends(0))
	over := add(t, s, "over", "server", ends(-1))
	later := add(t, s, "later", "server", ends(91))
	planned := add(t, s, "planned", "server", func(in *model.DeviceInput) { ends(10)(in); in.Status = "planned" })
	if i := lifeIssue(t, s, soon, health.WarrantyEnding); i == nil || i.Value == nil || *i.Value != 10 || i.Detail != dayAfter(today, 10) || i.Level != "warning" {
		t.Errorf("10 days left: %+v", i)
	}
	if i := lifeIssue(t, s, last, health.WarrantyEnding); i == nil || i.Value == nil || *i.Value != 0 {
		t.Errorf("its last day: %+v", i)
	}
	for _, id := range []int64{over, later, planned} {
		if i := lifeIssue(t, s, id, health.WarrantyEnding); i != nil {
			t.Errorf("device %d: %+v", id, i)
		}
	}
	// The days of the settings decide when the notice begins.
	write(t, s, func(tx *sql.Tx) error { return s.SetSetting(ctx, tx, "health.warranty_days", "5", "ops") })
	if _, err := s.RecheckIssues(ctx); err != nil {
		t.Fatal(err)
	}
	if lifeIssue(t, s, soon, health.WarrantyEnding) != nil || lifeIssue(t, s, last, health.WarrantyEnding) == nil {
		t.Error("the notice did not follow the setting")
	}

	// The model's days, kept once, in another case than the devices are recorded with.
	old := add(t, s, "old", "server", func(in *model.DeviceInput) { in.RecordedManufacturer, in.RecordedModel = "Example", "EX-1100" })
	keep := keepModel(t, s, "EXAMPLE", "ex-1100", ptr("2026-01-31"), ptr(today))
	if d := get(t, s, old); d.EndOfSupport == nil || *d.EndOfSupport != today || d.EndOfSale == nil || *d.EndOfSale != "2026-01-31" {
		t.Errorf("the device does not have its model's days: %v %v", d.EndOfSale, d.EndOfSupport)
	}
	// Its last day of support is a day it is supported.
	if i := lifeIssue(t, s, old, health.EndOfSupport); i != nil {
		t.Errorf("on the last day: %+v", i)
	}
	m, err := s.GetStoredModel(ctx, s.Read(), keep)
	if err != nil || m.Devices != 1 {
		t.Fatalf("%+v %v", m, err)
	}
	write(t, s, func(tx *sql.Tx) error {
		in := m.DeviceModelInput
		in.EndOfSupport = ptr(dayAfter(today, -1))
		return s.UpdateStoredModel(ctx, tx, keep, m.Version, &in)
	})
	if i := lifeIssue(t, s, old, health.EndOfSupport); i == nil || i.Subject != "Example EX-1100" || i.Detail != dayAfter(today, -1) {
		t.Errorf("after the last day: %+v", i)
	}
	// Forgetting the days closes it.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteStoredModel(ctx, tx, keep, m.Version+1) })
	if i := lifeIssue(t, s, old, health.EndOfSupport); i != nil || get(t, s, old).EndOfSupport != nil {
		t.Errorf("after the days were forgotten: %+v", i)
	}
}

// The day changes under the issues: the daily recheck opens and closes what a new day changes,
// shown here by moving the days back in the database as the days going by would.
func TestRecheckLife(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	today, _ := s.Today(ctx)
	id := add(t, s, "node", "server", func(in *model.DeviceInput) {
		in.WarrantyEnds = ptr(dayAfter(today, 3))
		in.RecordedManufacturer, in.RecordedModel = "Example", "EX-2200"
	})
	keepModel(t, s, "Example", "EX-2200", nil, ptr(today))
	if lifeIssue(t, s, id, health.WarrantyEnding) == nil || lifeIssue(t, s, id, health.EndOfSupport) != nil {
		t.Fatal("the issues to begin with")
	}
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE devices SET warranty_ends = ? WHERE id = ?", dayAfter(today, -1), id); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE device_models SET end_of_support = ?", dayAfter(today, -1))
		return err
	})
	changed, err := s.RecheckLife(ctx)
	if err != nil || !slices.Equal(changed, []int64{id}) {
		t.Fatalf("%v %v", changed, err)
	}
	if lifeIssue(t, s, id, health.WarrantyEnding) != nil || lifeIssue(t, s, id, health.EndOfSupport) == nil {
		t.Error("the issues of the next day")
	}
	// A day that changes nothing changes nothing.
	if changed, err := s.RecheckLife(ctx); err != nil || len(changed) != 0 {
		t.Errorf("again: %v %v", changed, err)
	}
}

// A day is a day, written one way; an empty one is none.
func TestLifeDays(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	for _, bad := range []string{"2027-02-30", "31.03.2027", "2027-3-31", "1899-12-31", "tomorrow"} {
		in := device("node")
		in.WarrantyEnds = ptr(bad)
		err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.CreateDevice(ctx, tx, &in, false); return err })
		var fe *FieldError
		if !errors.As(err, &fe) || fe.Field != "warranty_ends" || fe.Code != "invalid" {
			t.Errorf("%q: %v", bad, err)
		}
	}
	id := add(t, s, "node", "server", func(in *model.DeviceInput) {
		in.BoughtOn, in.WarrantyEnds, in.SupportContract, in.SupportNumber = ptr(" 2024-02-29 "), ptr(" "), " Next business day ", " ESC-1 "
	})
	d := get(t, s, id)
	if d.BoughtOn == nil || *d.BoughtOn != "2024-02-29" || d.WarrantyEnds != nil || d.SupportContract != "Next business day" || d.SupportNumber != "ESC-1" {
		t.Errorf("%v %v %q %q", d.BoughtOn, d.WarrantyEnds, d.SupportContract, d.SupportNumber)
	}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateStoredModel(ctx, tx, &model.DeviceModelInput{Manufacturer: "Example", Model: " "})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Field != "model" {
		t.Errorf("a model with no name: %v", err)
	}
}

// The list of devices is narrowed and sorted by the days, and one with none comes last either way.
func TestLifeFilters(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	today, _ := s.Today(ctx)
	ends := func(n int) func(in *model.DeviceInput) {
		return func(in *model.DeviceInput) { in.WarrantyEnds = ptr(dayAfter(today, n)) }
	}
	add(t, s, "a-soon", "server", ends(20))
	add(t, s, "b-later", "server", ends(200))
	add(t, s, "c-over", "server", ends(-3))
	add(t, s, "d-none", "server", func(in *model.DeviceInput) { in.RecordedManufacturer, in.RecordedModel = "Example", "EX-1100" })
	keepModel(t, s, "Example", "EX-1100", nil, ptr(dayAfter(today, -10)))
	names := func(f DeviceFilter) []string {
		t.Helper()
		list, _, err := s.ListDevices(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.Name)
		}
		return out
	}
	for _, c := range []struct {
		f    DeviceFilter
		want []string
	}{
		{DeviceFilter{WarrantyWithin: 30, Sort: "name"}, []string{"a-soon"}},
		{DeviceFilter{WarrantyWithin: 365, Sort: "name"}, []string{"a-soon", "b-later"}},
		{DeviceFilter{WarrantyEnded: true, Sort: "name"}, []string{"c-over"}},
		{DeviceFilter{SupportEnded: true, Sort: "name"}, []string{"d-none"}},
		{DeviceFilter{Sort: "warranty"}, []string{"c-over", "a-soon", "b-later", "d-none"}},
		{DeviceFilter{Sort: "-warranty"}, []string{"b-later", "a-soon", "c-over", "d-none"}},
		{DeviceFilter{Sort: "-support"}, []string{"d-none", "a-soon", "b-later", "c-over"}},
	} {
		if got := names(c.f); !slices.Equal(got, c.want) {
			t.Errorf("%+v: %v", c.f, got)
		}
	}
}

// The warranties by month count from today to the end of the eleventh month on, with what ends
// soon, what has ended and what has no end on record beside them.
func TestWarranties(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	today, _ := s.Today(ctx)
	ends := func(day string) func(in *model.DeviceInput) {
		return func(in *model.DeviceInput) { in.WarrantyEnds = ptr(day) }
	}
	add(t, s, "today", "server", ends(today))
	add(t, s, "in-a-month", "server", ends(dayAfter(today, 31)))
	add(t, s, "over", "server", ends(dayAfter(today, -1)))
	add(t, s, "far", "server", ends(dayAfter(today, 400)))
	add(t, s, "none", "server", nil)
	w, err := s.Warranties(ctx, s.Read())
	if err != nil {
		t.Fatal(err)
	}
	if w.Today != today || w.Days != 90 || len(w.Months) != 12 || w.Months[0].Month != today[:7] {
		t.Fatalf("%+v", w)
	}
	var n int64
	at := map[string]int64{}
	for _, m := range w.Months {
		n += m.Devices
		at[m.Month] = m.Devices
	}
	if n != 2 || at[today[:7]] < 1 || at[dayAfter(today, 31)[:7]] < 1 {
		t.Errorf("by month: %+v", w.Months)
	}
	if w.Soon != 2 || w.Ended != 1 || w.None != 1 {
		t.Errorf("soon %d, ended %d, none %d", w.Soon, w.Ended, w.None)
	}
}

// Spare parts: kept by room, taken out and put in as steps of their own that cannot go below none,
// and a room that keeps some is not deleted with them in it.
func TestSpares(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, _ := fixture(t, s)
	var other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		other, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall B", WidthMM: 6000, DepthMM: 6000, TileMM: 600})
		return
	})
	spare := func(room int64, name string, quantity, minimum int64) int64 {
		t.Helper()
		var id int64
		write(t, s, func(tx *sql.Tx) (err error) {
			id, err = s.CreateSpare(ctx, tx, &model.SpareInput{RoomID: room, Name: name, Manufacturer: " Example ", PartNumber: "PN-1", Quantity: quantity, Minimum: minimum, Location: "Shelf 2"})
			return
		})
		return id
	}
	psu := spare(room, "Power supply", 4, 2)
	spare(room, "NVMe drive", 1, 4)
	spare(other, "Power supply", 2, 0)
	// The same name in the same room, in another case, is the same part.
	err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateSpare(ctx, tx, &model.SpareInput{RoomID: room, Name: "power SUPPLY"})
		return err
	})
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Code != "taken" {
		t.Errorf("the same name twice: %v", err)
	}
	if id, err := s.SpareIDByName(ctx, s.Read(), room, " Power supply "); err != nil || id != psu {
		t.Errorf("by name: %d %v", id, err)
	}
	list := func(f SpareFilter) []model.Spare {
		t.Helper()
		out, err := s.ListSpares(ctx, s.Read(), f)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := list(SpareFilter{})
	if len(all) != 3 || all[0].RoomName != "Hall A" || all[0].Name != "NVMe drive" || !all[0].Low || all[1].Low || all[0].SiteName != "Main" || all[1].Manufacturer != "Example" {
		t.Errorf("%+v", all)
	}
	if l := list(SpareFilter{Low: true}); len(l) != 1 || l[0].Name != "NVMe drive" {
		t.Errorf("low: %+v", l)
	}
	if l := list(SpareFilter{RoomID: other}); len(l) != 1 || l[0].RoomName != "Hall B" {
		t.Errorf("room: %+v", l)
	}
	if l := list(SpareFilter{Q: "shelf supply"}); len(l) != 2 {
		t.Errorf("words: %+v", l)
	}
	if o, err := s.GetOverview(ctx, s.Read()); err != nil || o.SparesLow != 1 {
		t.Errorf("overview: %v", err)
	}

	// Taking out three of four into a device leaves one, and fewer than the fewest.
	dev := add(t, s, "node", "server", nil)
	write(t, s, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, psu, -3, &dev) })
	p, err := s.GetSpare(ctx, s.Read(), psu)
	if err != nil || p.Quantity != 1 || !p.Low || p.Version != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	// Two more than there are: refused, with nothing taken.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, psu, -2, nil) })
	if !errors.As(err, &fe) || fe.Code != "too_many" || fe.Field != "count" {
		t.Errorf("too many: %v", err)
	}
	// Into a device that is not there: refused.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, psu, -1, ptr(int64(9999))) })
	if !errors.As(err, &fe) || fe.Field != "device_id" {
		t.Errorf("no such device: %v", err)
	}
	// More than a room keeps of one part: refused.
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, psu, maxSpares, nil) })
	if !errors.As(err, &fe) || fe.Code != "invalid" {
		t.Errorf("too many in: %v", err)
	}
	// A part that is not there.
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, 9999, 1, nil) }); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such part: %v", err)
	}
	write(t, s, func(tx *sql.Tx) error { return s.MoveSpare(ctx, tx, psu, 2, nil) })
	if p, _ := s.GetSpare(ctx, s.Read(), psu); p.Quantity != 3 || p.Low {
		t.Errorf("put back: %+v", p)
	}

	// The room keeps parts: it is not deleted with them in it.
	var r *model.Room
	r, err = s.GetRoom(ctx, s.Read(), other)
	if err != nil {
		t.Fatal(err)
	}
	err = s.Write(ctx, func(tx *sql.Tx) error { return s.DeleteRoom(ctx, tx, other, r.Version) })
	var iu *InUseError
	if !errors.As(err, &iu) {
		t.Errorf("a room that keeps parts: %v", err)
	}
}
