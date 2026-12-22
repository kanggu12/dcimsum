package importer

import (
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/kanggu12/dcimsum/internal/facts"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// An import looks at each device once, when all of the file is in, and finds what looking at each as
// it was changed did: a serial number that is another one than the machine says, and a model whose
// support is over. One that stores nothing leaves them alone.
func TestImportRechecksTheDevices(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	d.Devices = []Device{
		{Name: "n1", Kind: "server", Site: "North", Room: "Hall A", Rack: d.Racks[0].Name, Serial: "SN-1", HostIP: "192.0.2.51"},
		{Name: "leaf", Kind: "switch", Site: "North", Room: "Hall A", Rack: d.Racks[0].Name},
		{Name: "leaf2", Kind: "switch", Site: "North", Room: "Hall A", Rack: d.Racks[0].Name},
	}
	d.Cables, d.Reservations = []Cable{{Kind: "copper", A: End{"n1", "eth0"}, B: &End{"leaf", "Ethernet1"}}}, nil
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	id, err := s.DeviceIDByName(ctx, s.Read(), "n1")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		r, err := s.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, r, id, "ssh", &store.Observation{Facts: map[string]any{"system.serial": "SN-1"},
			Owned:     func(k string) bool { return facts.OwnedBy("ssh", k) },
			Neighbors: []model.ObservedNeighbor{{LocalPort: "eth0", SystemName: "leaf", PortID: "Ethernet1"}}}, "ok", "", "", 10)
	}); err != nil {
		t.Fatal(err)
	}
	found := func() (out []string) {
		t.Helper()
		for _, q := range []string{"SELECT kind || ' ' || field FROM drift_items WHERE device_id = ?", "SELECT 'issue ' || code FROM issues WHERE closed_at IS NULL AND device_id = ?"} {
			rows, err := s.Read().Query(q, id)
			if err != nil {
				t.Fatal(err)
			}
			defer rows.Close()
			for rows.Next() {
				var v string
				if err := rows.Scan(&v); err != nil {
					t.Fatal(err)
				}
				out = append(out, v)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := found(); len(got) != 0 {
		t.Fatalf("before: %v", got)
	}
	d.Devices[0].Serial, d.Devices[0].WarrantyEnds = "SN-2", "2020-01-31"
	d.Devices[0].Has = map[string]bool{"name": true, "serial": true, "warranty_ends": true}
	d.Models = []Model{{Manufacturer: "Example", Model: "EX-1", EndOfSupport: "2020-01-31"}}
	d.Devices[0].Manufacturer, d.Devices[0].Model = "Example", "EX-1"
	d.Devices[0].Has["manufacturer"], d.Devices[0].Has["model"] = true, true
	if res := run(t, s, d, Options{Mode: "update", DryRun: true}); res.Applied || len(res.Problems) > 0 {
		t.Fatalf("%+v", res)
	}
	if got := found(); len(got) != 0 {
		t.Fatalf("after one that stores nothing: %v", got)
	}
	if res := run(t, s, d, Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	got := found()
	// The same device looked at again by itself says the same.
	if err := s.Write(ctx, func(tx *sql.Tx) error { return store.RecomputeDrift(ctx, tx, id) }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RecheckIssues(ctx); err != nil {
		t.Fatal(err)
	}
	if again := found(); !slices.Equal(got, again) || !slices.Contains(got, "identity serial") || !slices.Contains(got, "issue life.end_of_support") {
		t.Errorf("the import found %v, and a look at the device %v", got, again)
	}
}
