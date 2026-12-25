package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// behind makes a gateway, a path that begins at it and a device that is reached by that.
func behind(t *testing.T, s *Store, name string) (gateway, path, dev int64) {
	t.Helper()
	ctx := AsSystem(context.Background(), "test")
	write(t, s, func(tx *sql.Tx) (err error) {
		if gateway, err = s.CreateGateway(ctx, tx, &model.GatewayInput{Name: name}); err != nil {
			return err
		}
		if path, err = s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "by " + name, GatewayID: &gateway}); err != nil {
			return err
		}
		in := device("at " + name)
		in.HostIP, in.AccessPathID, in.BMCAddress, in.BMCAccessPathID = ptr("10.1.0.7"), &path, ptr("10.1.0.8"), &path
		dev, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	return gateway, path, dev
}

// A path begins at a gateway, goes through hosts, or both; one that does neither is refused, and a gateway that a path
// begins at is not deleted.
func TestGatewaysAndPaths(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	g, path, dev := behind(t, s, "Busan")
	var fe *FieldError
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "nowhere"})
		return err
	}); !errors.As(err, &fe) || fe.Field != "hops" {
		t.Errorf("a path that leads nowhere: %v", err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "gone", GatewayID: ptr(int64(999))})
		return err
	}); !errors.As(err, &fe) || fe.Field != "gateway_id" {
		t.Errorf("a path at a gateway that is not there: %v", err)
	}
	p, err := s.GetAccessPath(ctx, s.Read(), path)
	if err != nil || p.GatewayID == nil || *p.GatewayID != g || p.GatewayName != "Busan" || len(p.Hops) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	v, err := s.GetGateway(ctx, s.Read(), g)
	if err != nil || v.Paths != 1 || v.Devices != 1 || v.Linked || v.ReadsNot != model.GatewayNotLinked || v.HasToken || v.Networks == nil {
		t.Fatalf("%+v %v", v, err)
	}
	var used *InUseError
	if err := s.Write(ctx, func(tx *sql.Tx) error { _, err := s.DeleteGateway(ctx, tx, g, v.Version); return err }); !errors.As(err, &used) || used.Blockers[0].Name != "by Busan" {
		t.Errorf("deleting one that is in use: %v", err)
	}
	// Its state is told with the device, once for both of its sides, and a change of it is no other version.
	now := model.Now()
	write(t, s, func(tx *sql.Tx) error {
		return s.NoteGateway(ctx, tx, g, &GatewayState{LinkedAt: &now, SeenAt: &now, Address: "203.0.113.5", Networks: model.Tags{"10.0.0.0/8"}, Links: 1})
	})
	d, err := s.GetDevice(ctx, s.Read(), dev)
	if err != nil || len(d.Gateways) != 1 || !d.Gateways[0].Linked || d.Gateways[0].Name != "Busan" || !d.Gateways[0].Host || !d.Gateways[0].BMC {
		t.Fatalf("%+v %v", d.Gateways, err)
	}
	if v, err = s.GetGateway(ctx, s.Read(), g); err != nil || !v.Linked || !v.ReadsThere || v.Version != 1 || v.Networks[0] != "10.0.0.0/8" {
		t.Fatalf("%+v %v", v, err)
	}
	// A server that begins to lead has none of the connections.
	if were, err := s.UnlinkGateways(ctx); err != nil || !slices.Equal(were, []int64{g}) {
		t.Fatal(were, err)
	}
	if v, err = s.GetGateway(ctx, s.Read(), g); err != nil || v.Linked || v.LostWhy != model.GatewayServer || v.LostAt == nil || v.Links != 0 || v.Address == "" {
		t.Fatalf("%+v %v", v, err)
	}
}

// A token finds its gateway until another is made.
func TestGatewayToken(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	g, _, _ := behind(t, s, "Busan")
	for _, prefix := range []string{"aaaaaaaaaa", "bbbbbbbbbb"} {
		write(t, s, func(tx *sql.Tx) error { return s.SetGatewayToken(ctx, tx, g, prefix, "hash of "+prefix) })
	}
	if _, _, err := s.GatewayByToken(ctx, s.Read(), "aaaaaaaaaa"); !errors.Is(err, ErrNotFound) {
		t.Errorf("the token before: %v", err)
	}
	if id, hash, err := s.GatewayByToken(ctx, s.Read(), "bbbbbbbbbb"); err != nil || id != g || hash != "hash of bbbbbbbbbb" {
		t.Errorf("%d %q %v", id, hash, err)
	}
	if v, err := s.GetGateway(ctx, s.Read(), g); err != nil || !v.HasToken || v.TokenAt == nil {
		t.Errorf("%+v %v", v, err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error { return s.SetGatewayToken(ctx, tx, 999, "cccccccccc", "x") }); !errors.Is(err, ErrNotFound) {
		t.Errorf("of one that is not there: %v", err)
	}
}

// A gateway that is away for longer than a restart takes is one issue, whatever stands behind it, and none when nothing
// does or when it is back.
func TestGatewayOffline(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	g, path, dev := behind(t, s, "Busan")
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateGateway(ctx, tx, &model.GatewayInput{Name: "Unused"})
		return err
	})
	state := func(v *GatewayState) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.NoteGateway(ctx, tx, g, v) })
	}
	look := func(want ...string) {
		t.Helper()
		if _, err := s.Rewatch(ctx, Watched{}); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, append([]string{}, want...)) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	ago := func(d time.Duration) *model.Millis {
		at := model.Now() - model.Millis(d.Milliseconds())
		return &at
	}
	state(&GatewayState{LostAt: ago(time.Minute), LostWhy: model.GatewaySilent})
	look()
	state(&GatewayState{LostAt: ago(3 * time.Minute), LostWhy: model.GatewaySilent})
	look(": gateway.offline Busan critical")
	if list, _, err := s.ListIssues(ctx, s.Read(), IssueFilter{}); err != nil || list[0].Detail != "silent" {
		t.Errorf("%+v %v", list, err)
	}
	state(&GatewayState{LinkedAt: ago(0), SeenAt: ago(0)})
	look()
	// One that never connected, with a device that waits for it.
	state(&GatewayState{})
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE gateways SET created_at = ?", *ago(time.Hour))
		return err
	})
	look(": gateway.offline Busan critical")
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE devices SET access_path_id = NULL, bmc_access_path_id = NULL WHERE id = ?", dev)
		return err
	})
	look()
	_ = path
}

// A run that failed for a gateway that is away says nothing of the device.
func TestAGatewayAwayIsNoFaultOfTheDevice(t *testing.T) {
	s := open(t)
	_, run := watched(t, s, "gpu01")
	run("ssh", "status", "ok", "", map[string]any{"os.hostname": "gpu01"})
	run("ssh", "status", "failed", "gateway_offline", nil)
	run("ssh", "status", "failed", "gateway_offline", nil)
	if got := openCodes(t, s); len(got) != 0 {
		t.Errorf("%q", got)
	}
}

// What a gateway goes on with is worked out anew when something changed that it is made of, and not for a device that is
// reached in another way.
func TestPlanStamp(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	g, _, dev := behind(t, s, "Busan")
	other, _, elsewhere := behind(t, s, "Seoul")
	stamp := func(id int64) string {
		t.Helper()
		v, err := s.PlanStamp(ctx, s.Read(), id)
		if err != nil || v == "" {
			t.Fatalf("%q %v", v, err)
		}
		return v
	}
	edit := func(id int64) {
		t.Helper()
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		in := d.DeviceInput
		in.Description += "x"
		write(t, s, func(tx *sql.Tx) error { return s.UpdateDevice(ctx, tx, id, d.Version, &in, false) })
	}
	was, far := stamp(g), stamp(other)
	if was != stamp(g) {
		t.Error("another one though nothing changed")
	}
	edit(elsewhere)
	if stamp(g) != was {
		t.Error("a device behind another gateway is one of this one's")
	}
	if stamp(other) == far {
		t.Error("its own gateway does not notice it")
	}
	edit(dev)
	if stamp(g) == was {
		t.Error("a device behind it was changed, and that is not noticed")
	}
	for name, change := range map[string]func(tx *sql.Tx) error{
		"a credential": func(tx *sql.Tx) error {
			_, err := s.CreateCredential(ctx, tx, &model.CredentialInput{Name: "bmc", Kind: "bmc", Username: "admin", Sudo: "none"})
			return err
		},
		"an interval": func(tx *sql.Tx) error {
			_, err := tx.Exec("INSERT INTO settings (key, value, updated_at) VALUES ('collect.snmp_status_interval_min', '1', 1)")
			return err
		},
		"a key": func(tx *sql.Tx) error {
			return s.TrustHostKey(ctx, tx, "gateway#1", "10.1.0.7", 22, "ssh-ed25519", "SHA256:x", []byte("key"))
		},
	} {
		was := stamp(g)
		write(t, s, change)
		if stamp(g) == was {
			t.Errorf("%s was changed, and that is not noticed", name)
		}
	}
}

// A gateway that connects from an address that it never had before is told for a day, but for the first one since its token
// was made.
func TestGatewayFromElsewhere(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	g, _, _ := behind(t, s, "Busan")
	from := func(address string, want bool) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error {
			fresh, err := s.NoteGatewayFrom(ctx, tx, g, address)
			if fresh != want {
				t.Errorf("%s: %v", address, fresh)
			}
			return err
		})
	}
	told := func(want bool) {
		t.Helper()
		if _, err := s.Rewatch(ctx, Watched{}); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); slices.Contains(got, ": gateway.elsewhere Busan warning") != want {
			t.Errorf("%q", got)
		}
	}
	now := model.Now()
	write(t, s, func(tx *sql.Tx) error { return s.NoteGateway(ctx, tx, g, &GatewayState{LinkedAt: &now}) })
	from("203.0.113.9", false)
	from("203.0.113.9", false)
	told(false)
	from("198.51.100.7", true)
	told(true)
	// What the hub writes down of it afterwards leaves that alone.
	write(t, s, func(tx *sql.Tx) error { return s.NoteGateway(ctx, tx, g, &GatewayState{LinkedAt: &now}) })
	told(true)
	v, err := s.GetGateway(ctx, s.Read(), g)
	if err != nil || len(v.Addresses) != 2 || v.Addresses[0].Address != "198.51.100.7" || v.Programs == nil {
		t.Errorf("%+v %v", v, err)
	}
	from("203.0.113.9", false)
	write(t, s, func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE gateways SET new_from_at = new_from_at - 86400001")
		return err
	})
	told(false)
	for i := range 30 {
		from("192.0.2."+itoa(i), true)
	}
	write(t, s, func(tx *sql.Tx) error { return s.SetGatewayToken(ctx, tx, g, "p", "h") })
	told(false)
	from("198.51.100.9", false)
}

// A server that was stopped for longer than a gateway may be away, and one that begins to lead after nobody did, says
// nothing of the gateways before they had the time to come back. What was open before stays open until then: it neither
// ends nor begins anew.
func TestGatewaysAfterARestart(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	g, _, _ := behind(t, s, "Busan")
	other, _, _ := behind(t, s, "Seoul")
	look := func(unknown bool, want ...string) {
		t.Helper()
		if _, err := s.Rewatch(ctx, Watched{GatewaysUnknown: unknown}); err != nil {
			t.Fatal(err)
		}
		if got := openCodes(t, s); !slices.Equal(got, append([]string{}, want...)) {
			t.Errorf("%q, want %q", got, want)
		}
	}
	state := func(id int64, v *GatewayState) {
		t.Helper()
		write(t, s, func(tx *sql.Tx) error { return s.NoteGateway(ctx, tx, id, v) })
	}
	now := model.Now()
	long := now - 10*60*1000
	// One was away for a while, and the other one was there until the server was stopped as it should be.
	state(other, &GatewayState{LostAt: &long, LostWhy: model.GatewaySilent})
	state(g, &GatewayState{LinkedAt: &long, SeenAt: &long})
	look(false, ": gateway.offline Seoul critical")
	state(g, &GatewayState{SeenAt: &long, LostAt: &long, LostWhy: model.GatewayServer})
	if were, err := s.UnlinkGateways(ctx); err != nil || len(were) != 0 {
		t.Errorf("%v %v", were, err)
	}
	began := func() (at model.Millis) {
		if err := s.Read().QueryRowContext(ctx, "SELECT opened_at FROM issues WHERE code = 'gateway.offline' AND subject = 'Seoul' AND closed_at IS NULL").Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	was := began()
	look(true, ": gateway.offline Seoul critical")
	// Since when it is away is as it was: what it read meanwhile is of that time.
	if v, err := s.GetGateway(ctx, s.Read(), g); err != nil || v.LostAt == nil || *v.LostAt != long {
		t.Errorf("%+v %v", v, err)
	}
	// It does not come back.
	look(false, ": gateway.offline Busan critical", ": gateway.offline Seoul critical")
	if at := began(); at != was {
		t.Errorf("the issue of before began anew: %d and %d", was, at)
	}
	state(g, &GatewayState{LinkedAt: &now, SeenAt: &now})
	state(other, &GatewayState{LinkedAt: &now, SeenAt: &now})
	look(true)
}

// A server whose BMC is reached on the same path as its system is one device on that path, as on the list that its
// number leads to.
func TestDevicesOnAPath(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	g, path, _ := behind(t, s, "Busan")
	var bmcOnly int64
	write(t, s, func(tx *sql.Tx) (err error) {
		if bmcOnly, err = s.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "for BMCs", GatewayID: &g}); err != nil {
			return err
		}
		in := device("two ways")
		in.HostIP, in.AccessPathID, in.BMCAddress, in.BMCAccessPathID = ptr("10.1.0.17"), &path, ptr("10.1.0.18"), &bmcOnly
		_, err = s.CreateDevice(ctx, tx, &in, false)
		return err
	})
	for id, want := range map[int64]int64{path: 2, bmcOnly: 1} {
		p, err := s.GetAccessPath(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		_, total, err := s.ListDevices(ctx, s.Read(), DeviceFilter{AccessPathID: id})
		if err != nil || p.Devices != want || total != want {
			t.Errorf("%s: %d devices and %d on the list, not %d (%v)", p.Name, p.Devices, total, want, err)
		}
	}
}

// What a BMC is read with is what it answered over the last time, and not what was tried in vain since.
func TestLastRunSource(t *testing.T) {
	s := open(t)
	ctx := AsSystem(context.Background(), "test")
	_, _, dev := behind(t, s, "Busan")
	for _, c := range []struct{ source, outcome, want string }{
		{"redfish", "failed", ""}, {"ipmi", "ok", "ipmi"}, {"redfish", "failed", "ipmi"}, {"redfish", "partial", "redfish"}, {"ipmi", "failed", "redfish"},
	} {
		write(t, s, func(tx *sql.Tx) error {
			run, err := s.StartRun(ctx, tx, dev, c.source, "status", nil)
			if err != nil {
				return err
			}
			class := ""
			if c.outcome == "failed" {
				class = "unreachable"
			}
			return s.FinishRun(ctx, tx, run, dev, c.source, nil, c.outcome, class, "", 1)
		})
		if got, err := s.LastRunSource(ctx, s.Read(), dev); err != nil || got != c.want {
			t.Errorf("after %s %s: %q and not %q (%v)", c.source, c.outcome, got, c.want, err)
		}
	}
}
