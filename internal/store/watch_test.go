package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// openCodes are the open issues, as "code subject level" with what each is of, sorted.
func openCodes(t *testing.T, s *Store) []string {
	t.Helper()
	list, _, err := s.ListIssues(context.Background(), s.Read(), IssueFilter{})
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, i := range list {
		at := i.DeviceName
		if i.DeviceID == 0 {
			at = strings.TrimSpace(i.RoomName + " " + i.RackName)
		}
		out = append(out, strings.Join(strings.Fields(at+": "+i.Code+" "+i.Subject+" "+i.Level), " "))
	}
	slices.Sort(out)
	return out
}

// What is wrong with racks, rooms and dcimsum itself is found, stays one issue while it lasts, and ends.
func TestRewatch(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, run := watched(t, s, "gpu01")
	var rack, room, spare int64
	write(t, s, func(tx *sql.Tx) error {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"})
		if err != nil {
			return err
		}
		if room, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 10000, DepthMM: 10000, TileMM: 600}); err != nil {
			return err
		}
		if rack, err = s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", PowerBudgetW: ptr(int64(1000)), MaxWeightKG: ptr(40.0)}); err != nil {
			return err
		}
		if _, err := tx.Exec("UPDATE devices SET rack_id = ?, weight_kg = 45.5", rack); err != nil {
			return err
		}
		if spare, err = s.CreateSpare(ctx, tx, &model.SpareInput{RoomID: room, Name: "Fan", Quantity: 1, Minimum: 2}); err != nil {
			return err
		}
		old := model.Now() - 400*24*hourMS
		for _, q := range []string{
			"INSERT INTO clusters (name, kind, error, answered_at, created_at, updated_at) VALUES ('gpu', 'kubernetes', 'timeout', " + itoa(int(old)) + ", 1, 1), ('hiccup', 'kubernetes', 'timeout', " + itoa(int(model.Now())) + ", 1, 1)",
			"INSERT INTO netboxes (name, url, outcome, error, created_at, updated_at) VALUES ('nb', 'https://netbox.example.com', 'failed', 'auth', 1, 1)",
			"INSERT INTO secret_stores (name, url, auth, error, answered_at, created_at, updated_at) VALUES ('vault', 'https://vault.example.com', 'token', 'unreachable', NULL, 1, 1), ('once', 'https://vault2.example.com', 'token', 'unreachable', " + itoa(int(model.Now())) + ", 1, 1)",
			"INSERT INTO alert_channels (name, kind, failed_at, created_at, updated_at) VALUES ('ops', 'slack', " + itoa(int(old)) + ", 1, 1)",
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		for name, at := range map[string]any{"old": old, "new": model.Now(), "unknown": nil} {
			if _, err := tx.ExecContext(ctx, "INSERT INTO credentials (name, kind, username, secret, secret_at, created_at, updated_at) VALUES (?, 'ssh_password', 'root', ?, ?, 1, 1)", name, []byte{}, at); err != nil {
				return err
			}
		}
		return nil
	})
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_watts": 1200.0})
	look := func(w Watched) bool {
		t.Helper()
		changed, err := s.Rewatch(ctx, w)
		if err != nil {
			t.Fatal(err)
		}
		return changed
	}
	bad := Watched{BackupError: "no space left on device", DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 91.23, DiskFree: 1e9, BackupSize: 1e9}}
	if !look(bad) {
		t.Fatal("nothing changed")
	}
	want := []string{
		": alert.failed ops warning", ": backup.failed warning", ": cluster.unreachable gpu warning", ": netbox.failed nb warning", ": secret.old old warning",
		": secret_store.error vault warning", ": server.disk dc1 warning", "Hall A A01: rack.power_over warning", "Hall A A01: rack.weight_over warning", "Hall A: spare.low Fan warning",
	}
	if got := openCodes(t, s); !slices.Equal(got, want) {
		t.Fatalf("%q\nwant %q", got, want)
	}
	if look(bad) {
		t.Error("the same again is a change")
	}
	list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Code: health.RackPowerOver, RoomID: room})
	if err != nil || len(list) != 1 || *list[0].Value != 1200 || *list[0].Limit != 1000 || list[0].Unit != "watts" || *list[0].RoomID != room {
		t.Fatalf("%+v %v", list, err)
	}
	if list, _, _ := s.ListIssues(ctx, s.Read(), IssueFilter{Site: true}); len(list) != 8 {
		t.Errorf("%d are of a room or of the installation", len(list))
	}
	// A store that answered with something missing and then does not answer for once is not well either.
	for _, q := range []string{"UPDATE secret_stores SET error = 'not_configured', asked_at = 5, answered_at = 5 WHERE name = 'vault'", "UPDATE secret_stores SET error = 'timeout', asked_at = " + itoa(int(model.Now())) + ", answered_at = " + itoa(int(model.Now())-1000) + " WHERE name = 'vault'"} {
		write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec(q); return err })
		look(bad)
		if got := openCodes(t, s); !slices.Contains(got, ": secret_store.error vault warning") {
			t.Errorf("%s: %q", q, got)
		}
	}
	// A server started a moment ago has not looked at its backups yet: that is no end of what was wrong with them.
	if look(Watched{BackupUnknown: true, DiskRoom: bad.DiskRoom}) {
		t.Error("a new start is a change")
	}
	// A little under the budget it is still over, as it is a moment later.
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_watts": 990.0})
	look(Watched{DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 89}})
	write(t, s, func(tx *sql.Tx) error {
		for _, q := range []string{"UPDATE clusters SET error = ''", "UPDATE netboxes SET outcome = 'done'", "UPDATE secret_stores SET error = ''", "UPDATE alert_channels SET failed_at = NULL", "UPDATE devices SET weight_kg = 20", "UPDATE spares SET quantity = 2"} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
		return s.SetSetting(ctx, tx, "health.secret_days", "0", "")
	})
	look(Watched{DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 89}})
	if got, want := openCodes(t, s), []string{": server.disk dc1 warning", "Hall A A01: rack.power_over warning"}; !slices.Equal(got, want) {
		t.Fatalf("%q\nwant %q", got, want)
	}
	// Its BMC does not answer once, which is no end of it: what it said before still counts.
	run("redfish", "status", "failed", "timeout", nil)
	look(Watched{DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 89}})
	if still, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Code: health.RackPowerOver}); err != nil || len(still) != 1 || still[0].ID != list[0].ID {
		t.Errorf("after one read that failed: %+v %v", still, err)
	}
	// Silent for longer than it takes to read it again, it was unplugged: it counts as nothing.
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE device_now SET power_seen_at = power_seen_at - 900000")
		return err
	})
	look(Watched{DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 89}})
	if still, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Code: health.RackPowerOver}); err != nil || len(still) != 0 {
		t.Errorf("after it was unplugged: %+v %v", still, err)
	}
	run("redfish", "status", "ok", "", map[string]any{"bmc.power_watts": 900.0})
	look(Watched{DiskRoom: DiskRoom{Server: "dc1", DiskUsed: 80}})
	if got := openCodes(t, s); len(got) != 0 {
		t.Fatalf("%q", got)
	}
	_ = spare
}

// A part of the chain of power that carries more than its rating is an issue of the PDU, or of the room of its panel.
func TestPowerOverItsRating(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "srv")
	var pdu int64
	write(t, s, func(tx *sql.Tx) error {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"})
		if err != nil {
			return err
		}
		room, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 10000, DepthMM: 10000, TileMM: 600})
		if err != nil {
			return err
		}
		source, err := s.CreatePowerSource(ctx, tx, &model.PowerSourceInput{Name: "UPS-A", Kind: "ups", RatedW: ptr(int64(3000))})
		if err != nil {
			return err
		}
		panel, err := s.CreatePowerPanel(ctx, tx, &model.PowerPanelInput{RoomID: room, SourceID: &source, Name: "PP-A", Phases: 3})
		if err != nil {
			return err
		}
		circuit, err := s.CreatePowerCircuit(ctx, tx, &model.PowerCircuitInput{PanelID: panel, Name: "3", Volts: 230, Amps: 10, Phases: 1})
		if err != nil {
			return err
		}
		in := device("pdu-a")
		in.Kind, in.PDUVolts, in.PDUAmps, in.PDUPhases = "pdu", ptr(int64(230)), ptr(int64(16)), 1
		if pdu, err = s.CreateDevice(ctx, tx, &in, false); err != nil {
			return err
		}
		if err := s.SetPDUCircuit(ctx, tx, pdu, &circuit); err != nil {
			return err
		}
		_, err = s.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: id, Port: "psu1"}, B: &model.CableEnd{DeviceID: pdu, Port: "1"}})
		return err
	})
	check := func(watts float64, want ...string) {
		t.Helper()
		run("redfish", "status", "ok", "", map[string]any{"bmc.power_watts": watts})
		if _, err := s.RecheckPower(ctx); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, append([]string{}, want...)) {
			t.Fatalf("at %v W: %q, want %q", watts, got, want)
		}
	}
	check(2000)
	check(2400, "Hall A: power.over PP-A / 3 critical")
	check(2280, "Hall A: power.over PP-A / 3 critical")
	check(3700, ": power.over UPS-A critical", "Hall A: power.over PP-A / 3 critical", "pdu-a: power.over pdu-a critical")
	// Not told of for once, it is over its rating all the same.
	run("redfish", "status", "failed", "timeout", nil)
	if _, err := s.RecheckPower(ctx); err != nil {
		t.Fatal(err)
	}
	if list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{Code: health.PowerOver}); err != nil || len(list) != 3 {
		t.Errorf("after one read that failed %d are over their rating, %v", len(list), err)
	}
	check(1000)
}

// A room and a device have limits of their own, a device's before its room's.
func TestPlaceLimits(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	id, run := watched(t, s, "db01")
	_, other := watched(t, s, "db02")
	var room int64
	write(t, s, func(tx *sql.Tx) error {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"})
		if err != nil {
			return err
		}
		if room, err = s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 10000, DepthMM: 10000, TileMM: 600}); err != nil {
			return err
		}
		rack, err := s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: "A01", WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active"})
		if err != nil {
			return err
		}
		_, err = tx.Exec("UPDATE devices SET rack_id = ?", rack)
		return err
	})
	run("ssh", "full", "ok", "", filled(92))
	other("ssh", "full", "ok", "", filled(92))
	set := func(scope string, id int64, l map[string]float64, want ...string) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { _, err := s.SetPlaceLimits(ctx, tx, scope, id, 0, l, "alice"); return err })
		if _, err := s.RecheckPlace(ctx, scope, id); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, append([]string{}, want...)) {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	set("room", room, map[string]float64{"disk_warning_percent": 95})
	set("device", id, map[string]float64{"disk_warning_percent": 80, "disk_critical_percent": 91}, "db01: filesystem /data critical")
	if l, err := s.ListPlaceLimits(ctx, s.Read(), id); err != nil || len(l) != 2 || l[0].Scope != "room" || l[0].Name != "Hall A" || l[1].Name != "db01" || l[1].Place != "Hall A / A01" || l[1].Limits["disk_critical_percent"] != 91 || l[1].By != "alice" {
		t.Fatalf("%+v %v", l, err)
	}
	set("device", id, map[string]float64{"disk_warning_percent": 0, "disk_critical_percent": 0})
	set("room", room, nil, "db02: filesystem /data warning")
	set("device", id, nil, "db01: filesystem /data warning", "db02: filesystem /data warning")
}

// The disk of each server is an issue of its own, whichever of them leads.
func TestDisksOfServers(t *testing.T) {
	if !storetest.Server() {
		t.Skip("a file has one server")
	}
	s := open(t)
	ctx := context.Background()
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO servers (id, name, address, certificate, version, session, alone, collects, started_at, seen_at, disk_used, disk_free, backup_size)
			VALUES ('1', 'one', 'a', '', 'test', '', 0, 1, `+s.now()+", "+s.now()+", 95, 1, 0), ('2', 'two', 'b', '', 'test', '', 0, 1, "+s.now()+", "+s.now()+", 10, 1000000, 0)")
		return err
	})
	for _, leads := range []DiskRoom{{Server: "one", DiskUsed: 95.4}, {Server: "two", DiskUsed: 10}} {
		if _, err := s.Rewatch(ctx, Watched{DiskRoom: leads}); err != nil {
			t.Fatal(err)
		}
		if got, want := openCodes(t, s), []string{": server.disk one warning"}; !slices.Equal(got, want) {
			t.Fatalf("with %s: %q, want %q", leads.Server, got, want)
		}
	}
	// Started again it is off the list for a moment, and gone it is after a while.
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM servers WHERE name = 'one'"); return err })
	for _, c := range []struct {
		later model.Millis
		want  []string
	}{{0, []string{": server.disk one warning"}}, {400_000, []string{}}} {
		if since, ok := s.away.Load("one"); ok {
			s.away.Store("one", since.(model.Millis)-c.later)
		}
		if _, err := s.Rewatch(ctx, Watched{DiskRoom: DiskRoom{Server: "two", DiskUsed: 10}}); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, c.want) {
			t.Fatalf("%d ms after it was gone: %q, want %q", c.later, got, c.want)
		}
	}
}

// A server of dcimsum that is gone without a word is an issue until it is back, or another has taken its place.
func TestLostServer(t *testing.T) {
	if !storetest.Server() {
		t.Skip("a file has one server")
	}
	s := open(t)
	ctx := context.Background()
	put := func(name string, started, seen time.Duration) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO servers (id, name, address, certificate, version, session, alone, collects, started_at, seen_at) VALUES (?, ?, ?, '', 'test', '', 0, 1, "+s.since(started)+", "+s.since(seen)+")", name+itoa(int(started.Seconds())), name, name)
			return err
		})
	}
	look := func(want ...string) {
		t.Helper()
		if _, err := s.Rewatch(ctx, Watched{}); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, append([]string{}, want...)) {
			t.Fatalf("%q, want %q", got, want)
		}
	}
	put("one", time.Hour, 0)
	put("two", time.Hour, 30*time.Second)
	look()
	put("three", time.Hour, 5*time.Minute)
	look(": server.lost three warning")
	// Off the list after a while, and still not back.
	write(t, s, func(tx *sql.Tx) error { _, err := tx.Exec("DELETE FROM servers WHERE name = 'three'"); return err })
	look(": server.lost three warning")
	put("three-b", 0, 0)
	look()
}
