package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// ibSees is a run of a device that read what its InfiniBand ports are plugged into.
func ibSees(t *testing.T, s *Store, id int64, ns ...model.ObservedNeighbor) {
	t.Helper()
	if ns == nil {
		ns = []model.ObservedNeighbor{}
	}
	ran(t, s, id, "ssh", "ok", &Observation{Facts: map[string]any{"os.kernel": "6.12"}, IBNeighbors: ns})
}

// joined records a cable between two ports.
func joined(t *testing.T, s *Store, a int64, ap string, b int64, bp string) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateCable(context.Background(), tx, &model.CableInput{Kind: "infiniband", Status: "connected",
			A: model.CableEnd{DeviceID: a, Port: ap}, B: &model.CableEnd{DeviceID: b, Port: bp}})
		if err != nil {
			return err
		}
		if err := RecomputeDrift(context.Background(), tx, a); err != nil {
			return err
		}
		return RecomputeDrift(context.Background(), tx, b)
	})
}

// TestInfiniBandNeighbors: what the machines see on the fabric becomes cables to record, matches the
// ones on record in each way a port is written, and shows a switch its ports.
func TestInfiniBandNeighbors(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	sw := newBox(t, s, "ib-sw1", func(d *model.DeviceInput) { d.Kind = "switch" })
	g1, g2 := newBox(t, s, "gpu01", nil), newBox(t, s, "gpu02", nil)
	const node = "0x0000000000200000"
	ibSees(t, s, g1,
		model.ObservedNeighbor{LocalPort: "mlx5_0/1", SystemName: "ib-sw1", PortID: "5", ChassisID: node},
		model.ObservedNeighbor{LocalPort: "ib1", LocalAlias: "mlx5_1/1", SystemName: "ib-sw1", PortID: "6", ChassisID: node},
		// Two machines wired to each other: each sees the other's adapter by its own name for it.
		model.ObservedNeighbor{LocalPort: "ib2", LocalAlias: "mlx5_2/1", SystemName: "gpu02", PortID: "mlx5_2/1", ChassisID: "0x0000000000140000"})
	ibSees(t, s, g2, model.ObservedNeighbor{LocalPort: "ib2", LocalAlias: "mlx5_2/1", SystemName: "gpu01", PortID: "mlx5_2/1", ChassisID: "0x0000000000130000"})

	links, err := s.CableLinks(ctx, s.Read(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := told(links), "gpu01 ib1 - ib-sw1 6; gpu01 ib2 - gpu02 ib2 both; gpu01 mlx5_0/1 - ib-sw1 5; "; got != want {
		t.Fatalf("links %q\nwant  %q", got, want)
	}
	for _, l := range links {
		if l.Medium != model.InfiniBand {
			t.Errorf("%+v is not an InfiniBand link", l)
		}
	}

	// On record by other spellings: the adapter for its first port, its name for a port that has an
	// interface, and the switch's own names for its ports.
	joined(t, s, g1, "mlx5_0", sw, "IB1/5")
	joined(t, s, g1, "mlx5_1/1", sw, "IB1/3/2")
	joined(t, s, g1, "ib2", g2, "ib2")
	if links, err = s.CableLinks(ctx, s.Read(), 0); err != nil || len(links) != 0 {
		t.Errorf("links left: %s %v", told(links), err)
	}
	for _, id := range []int64{g1, g2, sw} {
		if d, err := s.ListDrift(ctx, s.Read(), id); err != nil || len(d) != 0 {
			t.Errorf("device %d disagrees: %+v %v", id, d, err)
		}
		d, err := s.GetDevice(ctx, s.Read(), id)
		if err != nil {
			t.Fatal(err)
		}
		ports, err := s.DevicePorts(ctx, s.Read(), d, "", false)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ports {
			if p.State != "matches" {
				t.Errorf("%s %s is %s: %+v", d.Name, p.Port, p.State, p.Seen)
			}
		}
		if want := map[int64]int{g1: 3, g2: 1, sw: 2}[id]; len(ports) != want {
			t.Errorf("%s has %d ports, want %d: %+v", d.Name, len(ports), want, ports)
		}
	}
	// Asked for by its other name, a port is the one it is.
	d, _ := s.GetDevice(ctx, s.Read(), g1)
	if p, err := s.DevicePorts(ctx, s.Read(), d, "ib1", false); err != nil || len(p) != 1 || p[0].Port != "mlx5_1/1" {
		t.Errorf("ib1: %+v %v", p, err)
	}

	// Moved to another port of the switch, which is a difference now, at the machine and at the port.
	ibSees(t, s, g1, model.ObservedNeighbor{LocalPort: "mlx5_0/1", SystemName: "ib-sw1", PortID: "9", ChassisID: node})
	drifts, err := s.ListDrift(ctx, s.Read(), g1)
	if err != nil || len(drifts) != 1 || drifts[0].Kind != "cable" || drifts[0].Observed != "ib-sw1 9" {
		t.Errorf("moved: %+v %v", drifts, err)
	}
	// The run read no LLDP neighbors and took none out, and the other way round.
	ran(t, s, g1, "ssh", "ok", &Observation{Facts: map[string]any{"os.kernel": "6.12"}, Neighbors: []model.ObservedNeighbor{{LocalPort: "eth0", SystemName: "leaf", PortID: "Ethernet1"}}})
	all, err := s.ListNeighbors(ctx, s.Read(), g1)
	if err != nil || len(all) != 2 || all[0].Medium != model.Ethernet || all[1].Medium != model.InfiniBand {
		t.Errorf("both media: %+v %v", all, err)
	}
	ibSees(t, s, g1)
	if all, err = s.ListNeighbors(ctx, s.Read(), g1); err != nil || len(all) != 1 || all[0].LocalPort != "eth0" {
		t.Errorf("after the adapters went: %+v %v", all, err)
	}
}

// TestUnnamedSwitch: a switch that nobody named on the fabric is known by its GUID, from the first
// cable on record that leads to it.
func TestUnnamedSwitch(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	_, _, r := fixture(t, s)
	rack := &r
	sw, other := newBox(t, s, "A01 U40", func(d *model.DeviceInput) { d.Kind = "switch" }), newBox(t, s, "A01 U41", func(d *model.DeviceInput) { d.Kind = "switch" })
	const node = "0x0000000000210000"
	var gpus []int64
	for i := range 3 {
		id := newBox(t, s, fmt.Sprintf("gpu%02d", i+1), func(d *model.DeviceInput) { d.RackID, d.PositionU = rack, ptr(int64(i+1)) })
		ibSees(t, s, id, model.ObservedNeighbor{LocalPort: "mlx5_0/1", SystemName: node, PortID: fmt.Sprint(i + 1), ChassisID: node})
		gpus = append(gpus, id)
	}
	if l, err := s.CableLinks(ctx, s.Read(), 0); err != nil || len(l) != 0 {
		t.Fatalf("links to a switch nobody knows: %s %v", told(l), err)
	}
	joined(t, s, gpus[0], "mlx5_0/1", sw, "1")
	l, err := s.CableLinks(ctx, s.Read(), 0)
	if err != nil || told(l) != "gpu02 mlx5_0/1 - A01 U40 2; gpu03 mlx5_0/1 - A01 U40 3; " {
		t.Fatalf("after the first cable: %s %v", told(l), err)
	}
	d, err := s.GetDevice(ctx, s.Read(), sw)
	if err != nil {
		t.Fatal(err)
	}
	ports, err := s.DevicePorts(ctx, s.Read(), d, "", false)
	if err != nil || len(ports) != 3 || ports[0].State != "matches" || ports[1].State != "unrecorded" || ports[1].Seen[0].DeviceName != "gpu02" || ports[1].Seen[0].Medium != model.InfiniBand {
		t.Errorf("the switch's ports: %+v %v", ports, err)
	}
	up, err := s.RackUplinks(ctx, s.Read(), *rack)
	if err != nil || len(up) != 3 || slices.ContainsFunc(up, func(u model.RackUplink) bool { return u.PeerName != "A01 U40" || !u.Seen }) {
		t.Errorf("the rack's uplinks: %+v %v", up, err)
	}
	if drifts, err := s.ListDrift(ctx, s.Read(), gpus[0]); err != nil || len(drifts) != 0 {
		t.Errorf("the cable on record disagrees: %+v %v", drifts, err)
	}
	// As many cables to one as to another say nothing.
	joined(t, s, gpus[1], "mlx5_0/1", other, "2")
	if l, err = s.CableLinks(ctx, s.Read(), 0); err != nil || len(l) != 0 {
		t.Errorf("between two switches: %s %v", told(l), err)
	}
}

// atFirst is a database at the schema of the first release with a few rows in it.
func atFirst(t *testing.T) (*Store, []migration) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "dcimsum.db")
	if !storetest.Server() {
		// An empty file is a database at schema 0.
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := OpenAsIs(ctx, storetest.Where(t, path))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	ms, err := loadMigrations(s.folder())
	if err != nil {
		t.Fatal(err)
	}
	if s.d != nil {
		err = s.migrateServer(ctx, ms[:1])
	} else {
		err = s.migrateWith(ctx, ms[:1])
	}
	if err != nil {
		t.Fatal(err)
	}
	write(t, s, func(tx *sql.Tx) error {
		for _, st := range []string{
			"INSERT INTO devices (id, name, kind, created_at, updated_at) VALUES (9, 'gpu-01', 'server', 1, 2)",
			"INSERT INTO observed_neighbors (device_id, local_port, chassis_id, system_name, port_id, source) VALUES (9, 'eth0', 'AA:BB:CC:00:00:01', 'leaf-01.example.net', 'Ethernet1', 'ssh')",
			"INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES (4, 'kim', 'x', 'operator', 1, 2)",
		} {
			if _, err := tx.ExecContext(ctx, st); err != nil {
				return fmt.Errorf("%s: %w", st, err)
			}
		}
		return nil
	})
	return s, ms
}

// TestNeighborsOfTheFirstRelease: what LLDP had seen before is of Ethernet, and everything else of it
// is as it was.
func TestNeighborsOfTheFirstRelease(t *testing.T) {
	s, _ := atFirst(t)
	ctx := context.Background()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	n, err := s.ListNeighbors(ctx, s.Read(), 9)
	want := model.ObservedNeighbor{DeviceID: 9, LocalPort: "eth0", ChassisID: "AA:BB:CC:00:00:01", SystemName: "leaf-01.example.net", PortID: "Ethernet1", Source: "ssh", Medium: model.Ethernet}
	if err != nil || len(n) != 1 || n[0] != want {
		t.Errorf("%+v, %v", n, err)
	}
	keepsViews(t, s)
}

// TestColumnsAfterACut: MySQL keeps each statement of a migration as it comes. Cut off after any of
// them, the next start runs it again from the first.
func TestColumnsAfterACut(t *testing.T) {
	ctx := context.Background()
	if !storetest.Server() {
		t.Skip("a file is changed in one transaction")
	}
	s, ms := atFirst(t)
	if s.kind == Postgres {
		t.Skip("PostgreSQL changes the tables in one transaction")
	}
	i := slices.IndexFunc(ms, func(m migration) bool { return m.n == 4 })
	conn, err := s.w.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	all := s.statements(ms[i])
	for n := 1; n <= len(all); n++ {
		for _, st := range all[:n] {
			if _, err := conn.ExecContext(ctx, dialect.Own+st); err != nil {
				t.Fatalf("cut after %d: %s: %v", n, st, err)
			}
		}
	}
	conn.Close()
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ListNeighbors(ctx, s.Read(), 9); err != nil || len(n) != 1 || n[0].Medium != model.Ethernet {
		t.Errorf("%+v, %v", n, err)
	}
	keepsViews(t, s)
}

// keepsViews saves a view for the user the first release had.
func keepsViews(t *testing.T, s *Store) {
	t.Helper()
	write(t, s, func(tx *sql.Tx) error {
		_, err := s.CreateView(context.Background(), tx, 4, &model.SavedViewInput{Page: "devices", Name: "GPU servers", Query: "q=gpu"})
		return err
	})
}
