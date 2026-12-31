package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/metrics"
	"github.com/kanggu12/dcimsum/internal/model"
)

// placed adds a device of a kind in a rack, or in none when it is 0.
func placed(t *testing.T, s *Store, name, kind string, rack, u int64) int64 {
	t.Helper()
	in := device(name)
	in.Kind = kind
	if rack != 0 {
		in.RackID, in.PositionU = &rack, &u
	}
	var id int64
	write(t, s, func(tx *sql.Tx) (err error) {
		id, err = s.CreateDevice(context.Background(), tx, &in, false)
		return err
	})
	return id
}

// drew keeps a reading of power of a device at a time, by its BMC or over SNMP.
func drew(t *testing.T, s *Store, id int64, source string, at model.Millis, watts, inlet float64) {
	t.Helper()
	list := powered(watts, inlet)
	if source == "snmp" {
		list = metrics.From(map[string]any{"pdu.power_watts": watts})
	}
	write(t, s, func(tx *sql.Tx) error { return s.AddSamples(context.Background(), tx, id, source, at, list) })
}

// roll adds up the hours that are over until none is left, and gives how many rounds that took.
func roll(t *testing.T, s *Store, now model.Millis) (rounds int) {
	t.Helper()
	for {
		more, err := s.RollPlaces(context.Background(), now.Time())
		if err != nil {
			t.Fatal(err)
		}
		if rounds++; !more {
			return rounds
		}
		if rounds > 100 {
			t.Fatal("it never ends")
		}
	}
}

func text(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A graph of a place is the same whether its hours are added up already, some of them, or none.
func TestPlacesAreTheSameAddedUp(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	a, b, loose := placed(t, s, "a", "server", rack, 1), placed(t, s, "b", "server", rack, 3), placed(t, s, "loose", "server", 0, 0)
	now := model.Now()/hourMS*hourMS + 30*60_000
	// Three days: a the whole time, b from the second on, and the one in no rack in the last.
	for h := model.Millis(0); h < 72; h++ {
		at := now - 72*hourMS + h*hourMS
		drew(t, s, a, "bmc", at, 100+float64(h), 20+float64(h%7))
		if h >= 24 {
			drew(t, s, b, "bmc", at, 300, 22)
		}
		if h >= 48 {
			drew(t, s, loose, "bmc", at, 50, 31)
		}
	}
	type ask struct {
		room, rack int64
		back       model.Millis
	}
	asks := []ask{{0, 0, 72}, {0, 0, 24 * 30}, {room, 0, 72}, {0, rack, 72}, {0, rack, 24 * 30}, {0, 0, 5}, {room, 0, 5}}
	graphs := func() (out []string) {
		for _, k := range asks {
			g, err := s.GetPlaceGraph(ctx, s.Read(), k.room, k.rack, 0, now-k.back*hourMS, now, 300_000)
			if err != nil {
				t.Fatal(err)
			}
			first, err := s.FirstPlaceReading(ctx, s.Read(), k.room, k.rack, 0, now-k.back*hourMS)
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, text(t, g)+first.Time().String())
		}
		for _, m := range []string{"inlet", "power"} {
			for _, r := range []int64{0, room} {
				g, err := s.GetRackGraph(ctx, s.Read(), m, r, now-72*hourMS, now)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, text(t, g))
			}
		}
		return out
	}
	before := graphs()
	if g, _ := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, now-3*hourMS, now, 300_000); *g.Watts[1] != 100+70+300+50 || g.Devices[1] != 3 || *g.InletC[1] != 31 {
		t.Fatalf("everything two hours ago: %s", text(t, g))
	}
	for round := 0; ; round++ {
		more, err := s.RollPlaces(ctx, now.Time())
		if err != nil {
			t.Fatal(err)
		}
		for i, g := range graphs() {
			if g != before[i] {
				t.Fatalf("after %d rounds the graph %d is\n%s\nand was\n%s", round+1, i, g, before[i])
			}
		}
		if !more {
			break
		}
	}
	var hours int
	s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind = 'all'").Scan(&hours)
	if hours < 71 {
		t.Fatalf("%d hours are kept", hours)
	}
	// The hours that come after are kept as they end, and with nothing to do nothing is done.
	drew(t, s, a, "bmc", now+hourMS, 500, 20)
	if n := roll(t, s, now+3*hourMS); n != 2 {
		t.Errorf("two hours later it took %d rounds", n)
	}
	if n := roll(t, s, now+3*hourMS); n != 1 {
		t.Errorf("again it took %d rounds", n)
	}
	g, err := s.GetPlaceGraph(ctx, s.Read(), 0, rack, 0, now-20*hourMS, now+2*hourMS, 300_000)
	if err != nil || g.Watts[20] != nil || *g.Watts[21] != 500 || g.Watts[22] != nil {
		t.Errorf("the hour after: %s %v", text(t, g), err)
	}
}

// What was drawn in a rack stays in its graph when the device goes elsewhere or is deleted, once its
// hours are over; and the hours of a rack that is gone go with the old ones.
func TestPlacesKeepWhatWasThere(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, room, rack := fixture(t, s)
	var other int64
	write(t, s, func(tx *sql.Tx) (err error) {
		other, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
		return err
	})
	a := placed(t, s, "a", "server", rack, 1)
	gone := placed(t, s, "gone", "server", rack, 3)
	now := model.Now()/hourMS*hourMS + 30*60_000
	for h := model.Millis(1); h <= 5; h++ {
		drew(t, s, a, "bmc", now-h*hourMS, 100, 20)
		drew(t, s, gone, "bmc", now-h*hourMS, 40, 20)
	}
	roll(t, s, now)
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE devices SET rack_id = ? WHERE id = ?", other, a); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM devices WHERE id = ?", gone)
		return err
	})
	drew(t, s, a, "bmc", now, 100, 20)
	at := func(rack int64) string {
		// Up close as well, where the readings themselves would be those of the devices of now.
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, rack, 0, now-3*hourMS, now, 300_000)
		if err != nil {
			t.Fatal(err)
		}
		return text(t, g.Watts)
	}
	if g := at(other); g != "[null,null,null,100]" {
		t.Errorf("the rack it came to: %s", g)
	}
	write(t, s, func(tx *sql.Tx) error { return s.DeleteRack(ctx, tx, rack, 1) })
	if g, err := s.GetPlaceGraph(ctx, s.Read(), room, 0, 0, now-24*hourMS, now, 300_000); err != nil || text(t, g.Watts[20:]) != "[140,140,140,140,100]" {
		t.Errorf("the room: %s %v", text(t, g.Watts), err)
	}
	if err := s.PruneSamples(ctx, now-24*hourMS, now-3*hourMS, now-3*hourMS); err != nil {
		t.Fatal(err)
	}
	var racks, all int
	s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind = 'rack' AND place_id = ?", rack).Scan(&racks)
	s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind = 'all'").Scan(&all)
	if racks != 0 || all != 3 {
		t.Errorf("%d hours of the rack that is gone and %d of everything are left", racks, all)
	}
}

// The highest power of an hour is that of its devices together: not the highest of each added up, as
// they are not all at their highest at once, and not the average of the hour.
func TestPeakIsOfOneTime(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	a, b := placed(t, s, "a", "server", rack, 1), placed(t, s, "b", "server", rack, 3)
	now := model.Now()/hourMS*hourMS + 30*60_000
	hour := now - now%hourMS - 2*hourMS
	for i := model.Millis(0); i < 12; i++ {
		wa, wb := 100.0, 100.0
		if i == 2 {
			wa = 400
		}
		if i == 9 {
			wb = 700
		}
		// Not read at the same moment of the five minutes.
		drew(t, s, a, "bmc", hour+i*300_000+10_000, wa, 20)
		drew(t, s, b, "bmc", hour+i*300_000+200_000, wb, 20)
	}
	peak := func() (float64, float64) {
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, hour, hour+hourMS-1, 300_000)
		if err != nil || g.Watts[0] == nil || g.Peak[0] == nil {
			t.Fatalf("%s %v", text(t, g), err)
		}
		return *g.Watts[0], *g.Peak[0]
	}
	if w, p := peak(); w != 275 || p != 800 {
		t.Errorf("%v W on average and %v at the highest, want 275 and 800", w, p)
	}
	roll(t, s, now)
	if w, p := peak(); w != 275 || p != 800 {
		t.Errorf("added up: %v W on average and %v at the highest, want 275 and 800", w, p)
	}
	// Hours whose readings are gone keep what the room had in them.
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM samples"); err != nil {
			return err
		}
		return s.forgetPlaces(ctx, tx)
	})
	roll(t, s, now)
	if g, _ := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, hour, hour+hourMS-1, 300_000); g.Peak[0] == nil || *g.Peak[0] != 800 || *g.Watts[0] != 275 {
		t.Errorf("without the readings: %s", text(t, g))
	}
}

// A rack draws what its PDUs measure when all of them do, with the switches that have no BMC; with a
// PDU that is not read, or PDUs that feed only some of it or another rack too, it is its devices added up.
func TestRackPowerByItsPDUs(t *testing.T) {
	for _, c := range []struct {
		name    string
		a, b    float64
		cord    string
		watts   float64
		metered bool
	}{
		{"both measure", 320, 300, "", 620, true},
		{"one is silent", 320, 0, "", 500, false},
		{"they feed only some of it", 120, 100, "", 500, false},
		// What a device of the next rack draws would count there and here.
		{"one feeds the next rack", 320, 300, "neighbor", 500, false},
		{"a device hangs on the next rack", 320, 300, "node", 500, false},
		{"one feeds the other", 620, 300, "pdu-b", 500, false},
		{"a cord within the rack", 320, 300, "switch", 620, true},
		// What a PDU is plugged into itself is no device that it feeds.
		{"one on a UPS", 320, 300, "ups", 620, true},
		{"one on a PDU of the floor", 320, 300, "pdu-floor", 620, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			_, room, rack := fixture(t, s)
			server, run := watched(t, s, "node")
			write(t, s, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE devices SET rack_id = ?, position_u = 1 WHERE id = ?", rack, server)
				return err
			})
			placed(t, s, "switch", "switch", rack, 40)
			run("redfish", "full", "ok", "", map[string]any{"bmc.power_watts": 500.0, "bmc.inlet_temp_c": 23.0})
			ids := map[string]int64{"node": server}
			for i, w := range []float64{c.a, c.b} {
				id, read := watched(t, s, []string{"pdu-a", "pdu-b"}[i])
				ids[[]string{"pdu-a", "pdu-b"}[i]] = id
				write(t, s, func(tx *sql.Tx) error {
					_, err := tx.Exec("UPDATE devices SET kind = 'pdu', rack_id = ?, position_u = NULL WHERE id = ?", rack, id)
					return err
				})
				if w > 0 {
					read("snmp", "full", "ok", "", map[string]any{"pdu.power_watts": w})
				}
			}
			if c.cord != "" {
				var next int64
				write(t, s, func(tx *sql.Tx) (err error) {
					next, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A02", XMM: 600, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
					return err
				})
				ids["neighbor"], ids["switch"] = placed(t, s, "neighbor", "server", next, 1), placed(t, s, "switch-2", "switch", rack, 41)
				ids["ups"], ids["pdu-floor"] = placed(t, s, "ups", "ups", 0, 0), placed(t, s, "pdu-floor", "pdu", 0, 0)
				from := ids["pdu-a"]
				if c.cord == "node" {
					from = placed(t, s, "pdu-next", "pdu", next, 40)
				}
				write(t, s, func(tx *sql.Tx) error {
					_, err := s.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: ids[c.cord], Port: "PSU1"}, B: &model.CableEnd{DeviceID: from, Port: "7"}})
					return err
				})
			}
			stats, err := s.RackStatsOf(ctx, s.Read(), rack)
			if err != nil {
				t.Fatal(err)
			}
			if st := stats[rack]; st == nil || *st.PowerW != c.watts || st.PowerMetered != c.metered || st.PowerRead != 1 || *st.InletMaxC != 23 {
				t.Errorf("now: %s", text(t, st))
			}
			if r, err := s.GetRack(ctx, s.Read(), rack); err != nil || (r.PDUPowerW != nil) != c.metered || c.metered && *r.PDUPowerW != c.watts {
				t.Errorf("the rack: %s %v", text(t, r), err)
			}
			o, err := s.GetOverview(ctx, s.Read())
			if err != nil || o.Watts != c.watts || o.PowerRead != 1 || (o.PowerMetered == 1) != c.metered {
				t.Errorf("the front page: %v W of %d devices and %d racks, %v", o.Watts, o.PowerRead, o.PowerMetered, err)
			}
			write(t, s, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE racks SET power_budget_w = 510 WHERE id = ?", rack)
				return err
			})
			if o, _ := s.GetOverview(ctx, s.Read()); (o.OverBudget == 1) != (c.watts > 510) {
				t.Errorf("%d racks are over their budget", o.OverBudget)
			}
			now := model.Now()
			for _, k := range []struct {
				room, rack int64
				back       model.Millis
			}{{0, rack, 1}, {0, rack, 24}, {room, 0, 24}, {0, 0, 24}} {
				g, err := s.GetPlaceGraph(ctx, s.Read(), k.room, k.rack, 0, now-k.back*hourMS, now, 300_000)
				if err != nil {
					t.Fatal(err)
				}
				i := lastSaid(g)
				if g.Watts[i] == nil || *g.Watts[i] != c.watts || (g.Metered[i] == 1) != c.metered || g.Devices[i] != 1 {
					t.Errorf("room %d, rack %d, %d hours: %s", k.room, k.rack, k.back, text(t, g))
				}
			}
		})
	}
}

// A rack over a short time is drawn from the readings themselves. A device is read at its own moment:
// a step in which its next reading has not come yet has the one before, and one that fell silent goes.
func TestRackUpClose(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	a, b := placed(t, s, "a", "server", rack, 1), placed(t, s, "b", "server", rack, 3)
	now := model.Now() / 300_000 * 300_000
	for i := model.Millis(0); i < 12; i++ {
		drew(t, s, a, "bmc", now-hourMS+i*300_000+20_000, 100, 20+float64(i))
		// Late once, and silent for the last quarter of the hour.
		if i != 4 && i < 9 {
			drew(t, s, b, "bmc", now-hourMS+i*300_000+250_000, 200, 25)
		}
	}
	g, err := s.GetPlaceGraph(ctx, s.Read(), 0, rack, 0, now-hourMS, now-1, 300_000)
	if err != nil {
		t.Fatal(err)
	}
	if g.Step != 300_000 || g.Count != 12 || text(t, g.Watts) != "[300,300,300,300,300,300,300,300,300,300,300,100]" {
		t.Errorf("%s", text(t, g))
	}
	d, err := s.GetRackDevicesGraph(ctx, s.Read(), "inlet", rack, now-hourMS, now-1, 300_000)
	if err != nil {
		t.Fatal(err)
	}
	// From the top of the rack down, in the same steps.
	if d.From != g.From || d.Step != g.Step || d.Count != g.Count || len(d.Devices) != 2 || d.Devices[0].Name != "b" || *d.Devices[1].Last != 31 || *d.Devices[1].Values[3] != 23 || d.Devices[0].Values[11] != nil {
		t.Errorf("%s", text(t, d))
	}
	// Over a day both are by the hour.
	g, _ = s.GetPlaceGraph(ctx, s.Read(), 0, rack, 0, now-24*hourMS, now-1, 300_000)
	d, err = s.GetRackDevicesGraph(ctx, s.Read(), "power", rack, now-24*hourMS, now-1, 300_000)
	if err != nil || d.From != g.From || d.Step != hourMS || d.Step != g.Step || d.Count != g.Count || *d.Devices[1].Last != 100 {
		t.Errorf("%s %v", text(t, d), err)
	}
}

// A day longer ago than the readings are kept is drawn from its hours, which are.
func TestADayInThePast(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "node-1")
	now := model.Now() / hourMS * hourMS
	for at := now - 12*24*hourMS; at < now; at += 30 * 60_000 {
		write(t, s, func(tx *sql.Tx) error { return s.AddSamples(ctx, tx, id, "ssh", at, readings(1)) })
	}
	if err := s.PruneSamples(ctx, now-7*24*hourMS, now-180*24*hourMS, now-180*24*hourMS); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name     string
		from, to model.Millis
		step     int64
	}{
		{"ten days ago", now - 10*24*hourMS, now - 9*24*hourMS - 1, hourMS},
		{"across the day the readings begin", now - 8*24*hourMS, now - 6*24*hourMS - 1, hourMS},
		{"yesterday", now - 2*24*hourMS, now - 24*hourMS - 1, 300_000},
	} {
		g, err := s.DeviceGraph(ctx, s.Read(), id, c.from, c.to, 300_000, []string{"load.1m"})
		if err != nil {
			t.Fatal(err)
		}
		if len(g.Lines) != 1 || g.Step != c.step || g.Lines[0].Avg[0] == nil || c.step == hourMS && g.Lines[0].Avg[g.Count-1] == nil {
			t.Errorf("%s: a step of %d, %d lines", c.name, g.Step, len(g.Lines))
		}
	}
	// Half a year asked for of twelve days begins with them.
	if at, err := s.FirstReading(ctx, s.Read(), id, now-180*24*hourMS); err != nil || at != now-12*24*hourMS {
		t.Errorf("the first reading is of %v, %v", at.Time(), err)
	}
}

// Errors of a port are added up over a step, and those a switch tells by two ways are not doubled.
func TestCountsAddUp(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, _ := watched(t, s, "leaf-1")
	now := model.Now() / hourMS * hourMS
	errors := func(n int64) []metrics.Reading {
		return metrics.From(map[string]any{"net.traffic": []any{map[string]any{"name": "Ethernet1", "rx_bytes_per_sec": 1.0, "tx_bytes_per_sec": 1.0, "new_errors": n}}})
	}
	for i := model.Millis(0); i < 6; i++ {
		for _, source := range []string{"ssh", "snmp"} {
			write(t, s, func(tx *sql.Tx) error {
				return s.AddSamples(ctx, tx, id, source, now-hourMS+i*600_000, errors(int64(i)))
			})
		}
	}
	g, err := s.DeviceGraph(ctx, s.Read(), id, now-hourMS, now-1, 1800_000, []string{"net.errors", "net.rx"})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Lines) != 2 || text(t, g.Lines[1].Sum) != "[3,12]" || g.Lines[0].Sum != nil {
		t.Errorf("%s", text(t, g))
	}
	if g, _ = s.DeviceGraph(ctx, s.Read(), id, now-3*24*hourMS, now-1, 300_000, []string{"net.errors"}); *g.Lines[0].Sum[g.Count-1] != 15 {
		t.Errorf("by the hour: %s", text(t, g.Lines[0].Sum))
	}
}

// The example that comes in puts weeks behind the hours that are kept, and takes them along when it goes.
func TestPlacesAfterAFill(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id := placed(t, s, "a", "server", 0, 0)
	now := model.Now()/hourMS*hourMS + 30*60_000
	roll(t, s, now)
	write(t, s, func(tx *sql.Tx) error {
		return s.FillSamples(ctx, tx, id, "bmc", now-hourMS, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
			for h := model.Millis(48); h > 0; h-- {
				if !yield(now-h*hourMS, powered(100, 20)) {
					return
				}
			}
		})
	})
	drawn := func() int {
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, now-48*hourMS, now, 300_000)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, w := range g.Watts {
			if w != nil {
				n++
			}
		}
		return n
	}
	if n := drawn(); n != 48 {
		t.Errorf("%d hours before they are added up", n)
	}
	roll(t, s, now)
	if n := drawn(); n != 48 {
		t.Errorf("%d hours after", n)
	}
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM devices WHERE id = ?", id); err != nil {
			return err
		}
		return s.ClearExampleItems(ctx, tx)
	})
	roll(t, s, now)
	if n := drawn(); n != 0 {
		t.Errorf("%d hours of machines that never were", n)
	}
}

// lastSaid is the last step of a graph with something in it: the one before the last where the hour, or the five minutes,
// turned since the reading.
func lastSaid(g *PlaceGraph) int {
	if i := g.Count - 1; i == 0 || g.Devices[i] > 0 {
		return i
	}
	return g.Count - 2
}

// TestPlacePowerFromTheSystem: a machine whose BMC gives no power says to its operating system what it draws, and that
// is in the rack's power as it is now, over an hour and over a day; once its BMC says it, it is not counted twice.
func TestPlacePowerFromTheSystem(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	a, readA := watched(t, s, "a")
	b, readB := watched(t, s, "b")
	write(t, s, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE devices SET rack_id = ?, position_u = 1 WHERE id = ?", rack, a); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE devices SET rack_id = ?, position_u = 5 WHERE id = ?", rack, b)
		return err
	})
	is := func(when string, want float64) {
		t.Helper()
		stats, err := s.RackStatsOf(ctx, s.Read(), rack)
		if err != nil || stats[rack] == nil || stats[rack].PowerW == nil || *stats[rack].PowerW != want {
			t.Errorf("%s, now: %s %v", when, text(t, stats[rack]), err)
		}
		now := model.Now()
		for _, back := range []model.Millis{1, 24} {
			g, err := s.GetPlaceGraph(ctx, s.Read(), 0, rack, 0, now-back*hourMS, now, 300_000)
			if err != nil {
				t.Fatal(err)
			}
			i := lastSaid(g)
			if w := g.Watts[i]; w == nil || *w != want || g.Devices[i] != 2 {
				t.Errorf("%s, over %d hours: %s", when, back, text(t, g))
			}
			d, err := s.GetRackDevicesGraph(ctx, s.Read(), "power", rack, now-back*hourMS, now, 300_000)
			if err != nil || len(d.Devices) != 2 {
				t.Errorf("%s, each over %d hours: %s %v", when, back, text(t, d), err)
			}
		}
	}
	readA("redfish", "full", "ok", "", map[string]any{"bmc.power_watts": 300.0, "bmc.inlet_temp_c": 23.0})
	readB("redfish", "full", "ok", "", map[string]any{"bmc.inlet_temp_c": 24.0})
	readB("ssh", "full", "ok", "", map[string]any{"system.power_watts": 200.0})
	is("said by the system", 500)
	time.Sleep(2 * time.Millisecond)
	readB("redfish", "full", "ok", "", map[string]any{"bmc.power_watts": 210.0, "bmc.inlet_temp_c": 24.0})
	is("said by its BMC since", 510)
}

// TestPlacesOfWhatSystemsSay: hours in which only the operating system told what a machine drew are added up again too.
func TestPlacesOfWhatSystemsSay(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "n1")
	run("ssh", "status", "ok", "", map[string]any{"system.power_watts": 390.0})
	// Three days before now, like now.
	now := time.Now()
	var hour int64
	var data []byte
	if err := s.Read().QueryRow("SELECT hour, data FROM sample_hours WHERE device_id = ? AND source = 'ssh'", id).Scan(&hour, &data); err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error {
		for h := hour - 72; h < hour; h++ {
			if _, err := tx.Exec("INSERT INTO sample_hours (device_id, source, hour, data) VALUES (?, 'ssh', ?, ?)", id, h, data); err != nil {
				return err
			}
		}
		return s.forgetPlaces(ctx, tx)
	})
	for range 50 {
		more, err := s.RollPlaces(ctx, now.Add(2*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}
	g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, model.Millis((hour-72)*hourMS), model.Millis(hour*hourMS), 0)
	if err != nil {
		t.Fatal(err)
	}
	have := 0
	for _, w := range g.Watts {
		if w != nil {
			have++
		}
	}
	if have < g.Count/2 {
		t.Errorf("%d of %d parts of three days have a value", have, g.Count)
	}
}

// What a team drew and took stays its own when a rack goes to another, and each hour counts for the team it was of then.
func TestWhatTeamsUsed(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	teams := make([]int64, 2)
	write(t, s, func(tx *sql.Tx) (err error) {
		for i, name := range []string{"Blue", "Red"} {
			if teams[i], err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: name}}); err != nil {
				return err
			}
		}
		_, err = tx.Exec("UPDATE racks SET team_id = ? WHERE id = ?", teams[0], rack)
		return err
	})
	a, own := placed(t, s, "a", "server", rack, 1), placed(t, s, "own", "server", rack, 3)
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET team_id = ?, height_u = 2 WHERE id = ?", teams[1], own)
		return err
	})
	now := model.Now()/hourMS*hourMS + 30*60_000
	// An hour before anybody counted, then two that are counted as they end.
	for h := model.Millis(3); h >= 1; h-- {
		at := now - h*hourMS
		drew(t, s, a, "bmc", at, 100*float64(h), 20)
		drew(t, s, own, "bmc", at, 1000, 20)
		if h == 1 {
			// The rack is given to the other team, before the last hour is over.
			write(t, s, func(tx *sql.Tx) error {
				_, err := tx.Exec("UPDATE racks SET team_id = ? WHERE id = ?", teams[1], rack)
				return err
			})
		}
		roll(t, s, at+hourMS)
	}
	use, err := s.TeamsUsage(ctx, s.Read(), now-24*hourMS, now)
	if err != nil {
		t.Fatal(err)
	}
	of := func(name string) string {
		for _, x := range use {
			if x.Name == name {
				x.TeamRef = model.TeamRef{}
				return text(t, x)
			}
		}
		return ""
	}
	if got := of("Blue"); got != `{"id":0,"name":"","mark":"","kwh":0.5,"average_w":250,"peak_w":300,"hours":2,"units_average":1,"devices_average":1}` {
		t.Errorf("Blue: %s", got)
	}
	if got := of("Red"); got != `{"id":0,"name":"","mark":"","kwh":3.1,"average_w":1033.333,"peak_w":1100,"hours":3,"units_average":2.5,"devices_average":1.5}` {
		t.Errorf("Red: %s", got)
	}
}

// Somebody with a room and a team has the hours of both, each once, and by what is kept of them the same as added up from
// their devices: their rooms, the racks elsewhere that are the team's alone, and its devices among those of others.
func TestPlacesOfARoomAndATeam(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	var team, other int64
	var racks [2]int64
	write(t, s, func(tx *sql.Tx) (err error) {
		for _, one := range []struct {
			id   *int64
			name string
		}{{&team, "ours"}, {&other, "others"}} {
			if *one.id, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: one.name}}); err != nil {
				return err
			}
		}
		next, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "next", WidthMM: 9000, DepthMM: 9000, TileMM: 600})
		if err != nil {
			return err
		}
		for i, name := range []string{"all ours", "shared"} {
			if racks[i], err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: next, Name: name, WidthMM: 600, DepthMM: 1000, HeightU: 42, Status: "active"}); err != nil {
				return err
			}
		}
		return nil
	})
	now := model.Now()/hourMS*hourMS + 30*60_000
	for i, d := range []struct {
		rack, u, team int64
		watts         float64
	}{{rack, 1, 0, 1}, {rack, 3, team, 10}, {rack, 5, other, 100}, {racks[0], 1, team, 1000}, {racks[1], 1, team, 2000}, {racks[1], 3, other, 50000}, {0, 0, team, 4000}, {0, 0, other, 90000}} {
		id := placed(t, s, "d"+itoa(i), "server", d.rack, d.u)
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE devices SET team_id = ? WHERE id = ?", placeID(d.team), id)
			return err
		})
		for h := model.Millis(0); h < 50; h++ {
			drew(t, s, id, "bmc", now-50*hourMS+h*hourMS, d.watts, 20+float64(i))
		}
	}
	both := func(user int64) context.Context {
		return WithAccess(ctx, &Access{User: user, Grants: []Grant{{Room: room, Role: "viewer"}, {Team: team, Role: "viewer"}}})
	}
	graph := func(ctx context.Context) string {
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, now-48*hourMS, now, 300_000)
		if err != nil {
			t.Fatal(err)
		}
		if *g.Watts[20] != 7111 || g.Devices[20] != 6 || *g.InletC[20] != 26 || *g.Peak[20] != 7111 {
			t.Fatalf("an hour of a room and a team: %s", text(t, g))
		}
		return text(t, g)
	}
	before := graph(both(1))
	roll(t, s, now)
	if after := graph(both(1)); after != before {
		t.Errorf("by what is kept it is\n%s\nand was\n%s", after, before)
	}
	// Who has the same places has the same answer, which is worked out once for all of them.
	if ScopeKey(Together(both(1))) != ScopeKey(Together(both(2))) || ScopeKey(both(1)) == ScopeKey(both(2)) || ScopeKey(Together(ctx)) != "" {
		t.Error("two people with the same places do not share what is kept")
	}
}

// What stood beside a device of the team in a rack elsewhere, and is gone since, is in no hour of somebody with a room and
// that team: neither what drew it then nor how much.
func TestPlacesOfWhatOthersTookAway(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	var team, other, shared int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if team, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: "ours"}}); err != nil {
			return err
		}
		if other, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: "others"}}); err != nil {
			return err
		}
		next, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "next", WidthMM: 9000, DepthMM: 9000, TileMM: 600})
		if err != nil {
			return err
		}
		shared, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: next, Name: "shared", WidthMM: 600, DepthMM: 1000, HeightU: 42, Status: "active"})
		return err
	})
	now := model.Now()/hourMS*hourMS + 30*60_000
	var last int64
	for i, d := range []struct {
		rack, u, team int64
		watts         float64
	}{{rack, 1, 0, 1}, {rack, 3, team, 5}, {shared, 1, team, 10}, {shared, 3, other, 50000}} {
		last = placed(t, s, "d"+itoa(i), "server", d.rack, d.u)
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE devices SET team_id = ? WHERE id = ?", placeID(d.team), last)
			return err
		})
		for h := model.Millis(0); h < 50; h++ {
			drew(t, s, last, "bmc", now-50*hourMS+h*hourMS, d.watts, 20+float64(i))
		}
	}
	roll(t, s, now)
	both := WithAccess(ctx, &Access{User: 1, Grants: []Grant{{Room: room, Role: "viewer"}, {Team: team, Role: "viewer"}}})
	say := func(when string) {
		t.Helper()
		g, err := s.GetPlaceGraph(both, s.Read(), 0, 0, 0, now-48*hourMS, now, 300_000)
		if err != nil {
			t.Fatal(err)
		}
		if *g.Watts[20] != 16 || g.Devices[20] != 3 || *g.InletC[20] != 22 || *g.Peak[20] != 16 {
			t.Errorf("%s: %v W of %d devices, %v at most, %v C", when, *g.Watts[20], g.Devices[20], *g.Peak[20], *g.InletC[20])
		}
	}
	say("while it stands there")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET rack_id = NULL, position_u = NULL WHERE id = ?", last)
		return err
	})
	say("once it is gone")
	// The team takes its hours with it when it is deleted.
	write(t, s, func(tx *sql.Tx) error { return s.DeleteTeam(ctx, tx, team, 1) })
	var n int
	if err := s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind IN ('team', 'part') AND place_id NOT IN (?, ?)", other, partID(other, 0)).Scan(&n); err != nil {
		t.Fatal(err)
	}
	var theirs int
	if err := s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind = 'part' AND place_id >= ? AND place_id < ?", partID(other, 0), partID(other+1, 0)).Scan(&theirs); err != nil || theirs == 0 || n != theirs {
		t.Errorf("%d hours are left, %d of them of the other team: %v", n, theirs, err)
	}
}

// The example keeps the weeks of one device after the other. What is added up between two of them has only the first in it,
// and is added up again when the second is there: of everything, and of the example's own racks, rooms and teams.
func TestPlacesWhileTheExampleComes(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	site, room, rack := fixture(t, s)
	now := model.Now()/hourMS*hourMS + 30*60_000
	// Somebody's own server was there before, and what it drew is added up.
	readFor(t, s, placed(t, s, "own", "server", rack, 1), "bmc", int64(now)/hourMS-48, int64(now)/hourMS, map[string]any{"bmc.power_watts": 1000.0})
	roll(t, s, now)
	theirRoom, theirRack := annex(t, s, site, "Example")
	var team int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if team, err = s.CreateTeam(ctx, tx, &model.TeamInput{TeamFields: model.TeamFields{Name: "Example"}}); err != nil {
			return err
		}
		if _, err = tx.Exec("UPDATE racks SET team_id = ? WHERE id = ?", team, theirRack); err != nil {
			return err
		}
		for entity, id := range map[string]int64{"room": theirRoom, "rack": theirRack, "team": team} {
			if err := s.AddExampleItem(ctx, tx, entity, id); err != nil {
				return err
			}
		}
		return nil
	})
	for i, name := range []string{"example-1", "example-2"} {
		id := placed(t, s, name, "server", theirRack, int64(1+2*i))
		write(t, s, func(tx *sql.Tx) error {
			return s.FillSamples(ctx, tx, id, "bmc", now, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
				for h := model.Millis(48); h > 0 && yield(now-h*hourMS, powered(100, 20)); h-- {
				}
			})
		})
		// The work comes by after each of them.
		roll(t, s, now)
	}
	for _, c := range []struct {
		name             string
		room, rack, team int64
		watts            float64
	}{
		{"everything", 0, 0, 0, 1200}, {"their room", theirRoom, 0, 0, 200}, {"their rack", 0, theirRack, 0, 200}, {"their team", 0, 0, team, 200},
		{"the own room", room, 0, 0, 1000}, {"the own rack", 0, rack, 0, 1000},
	} {
		g, err := s.GetPlaceGraph(ctx, s.Read(), c.room, c.rack, c.team, now-24*hourMS, now-2*hourMS, 0)
		if err != nil {
			t.Fatal(err)
		}
		for i, w := range g.Watts {
			if w == nil || *w != c.watts {
				t.Errorf("%s: part %d of %d has %v W, want %v: %s", c.name, i, g.Count, w, c.watts, text(t, g.Watts))
				break
			}
		}
	}
}

// What is added up while the example is still being stored lacks the devices that came meanwhile, and is not kept: neither
// the hours of the places nor the highest of each device.
func TestPlacesAddedUpWhileTheExampleIsStored(t *testing.T) {
	inOneHour()
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	now := model.Now()/hourMS*hourMS + 30*60_000
	write(t, s, func(tx *sql.Tx) error { return s.AddExampleItem(ctx, tx, "rack", rack) })
	const devices, hours = 20, 30
	made := make([]int64, devices)
	for i := range made {
		made[i] = placed(t, s, fmt.Sprintf("example-%d", i), "server", rack, int64(1+2*i))
	}
	round := func() (more bool, err error) {
		if more, err = s.RollPlaces(ctx, now.Time()); err != nil {
			return false, err
		}
		again, err := s.RollPeaks(ctx, now.Time())
		return more || again, err
	}
	stored, ended := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			if _, err := round(); err != nil {
				ended <- err
				return
			}
			select {
			case <-stored:
				ended <- nil
				return
			default:
			}
		}
	}()
	for _, id := range made {
		write(t, s, func(tx *sql.Tx) error {
			return s.FillSamples(ctx, tx, id, "bmc", now, map[metrics.Series]uint64{}, func(yield func(model.Millis, []metrics.Reading) bool) {
				for h := model.Millis(hours); h > 0 && yield(now-h*hourMS, powered(100, 20)); h-- {
				}
			})
		})
	}
	close(stored)
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	for n := 0; ; n++ {
		more, err := round()
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
		if n > 200 {
			t.Fatal("it never ends")
		}
	}
	var short, peaks int
	if err := s.Read().QueryRow("SELECT count(*) FROM place_hours WHERE kind IN ('all', 'rack') AND watts IS NOT NULL AND watts <> ?", 100*devices).Scan(&short); err != nil {
		t.Fatal(err)
	}
	if err := s.Read().QueryRow("SELECT count(*) FROM device_peaks WHERE watts = 100").Scan(&peaks); err != nil {
		t.Fatal(err)
	}
	if short > 0 || peaks != devices {
		t.Errorf("%d hours lack a device, and %d of %d devices have their highest", short, peaks, devices)
	}
}

// An hour that has just begun has a place in the graphs once as many devices were read in it as in the one before, or after
// ten minutes: the power of the first few of them looked like all of it, dropped.
func TestPlacesInAnHourThatHasJustBegun(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, rack := fixture(t, s)
	hour := (model.Now()/hourMS - 5) * hourMS
	a, b := placed(t, s, "a", "server", rack, 1), placed(t, s, "b", "server", rack, 3)
	for h := model.Millis(1); h <= 3; h++ {
		drew(t, s, a, "bmc", hour-h*hourMS+60_000, 300, 20)
		drew(t, s, b, "bmc", hour-h*hourMS+60_000, 500, 30)
	}
	drew(t, s, a, "bmc", hour+60_000, 300, 20)
	last := func(name string, minute model.Millis, watts, inlet *float64) {
		t.Helper()
		from, to := hour-24*hourMS, hour+minute*60_000
		g, err := s.GetPlaceGraph(ctx, s.Read(), 0, 0, 0, from, to, 0)
		if err != nil {
			t.Fatal(err)
		}
		racks, err := s.GetRackGraph(ctx, s.Read(), "inlet", 0, from, to)
		if err != nil || len(racks.Racks) != 1 {
			t.Fatalf("%s %v", text(t, racks), err)
		}
		of := racks.Racks[0].Values
		if got, want := text(t, []*float64{g.Watts[g.Count-1], g.InletC[g.Count-1], of[len(of)-1]}), text(t, []*float64{watts, inlet, inlet}); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
		// The hour before is there either way.
		if w := g.Watts[g.Count-2]; w == nil || *w != 800 {
			t.Errorf("%s: the hour before has %s", name, text(t, w))
		}
	}
	last("one of two was read, after three minutes", 3, nil, nil)
	last("and after ten", 10, ptr(300.0), ptr(20.0))
	drew(t, s, b, "bmc", hour+4*60_000, 500, 30)
	last("both were read, after five minutes", 5, ptr(800.0), ptr(30.0))
}
