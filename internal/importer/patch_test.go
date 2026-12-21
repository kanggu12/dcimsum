package importer

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
)

// A patch panel keeps its paired ports through the dcimsum file, and the ports of its cables in
// the one form they are stored in.
func TestPanelTravels(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	d.Devices = append(d.Devices, Device{Name: "pp01", Kind: "patch_panel", Site: "North", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(40)), HeightU: ptr(int64(1)), PanelPorts: ptr(int64(24))})
	d.Cables = append(d.Cables, Cable{Kind: "fiber", A: End{"cn02", "eth0"}, B: &End{"pp01", "front 1"}})
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	out, err := Export(ctx, s, s.Read(), time.Unix(0, 0), ExportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(asJSON(t, out)), out); err != nil {
		t.Fatal(err)
	}
	var panel *Device
	for i := range out.Devices {
		if out.Devices[i].Name == "pp01" {
			panel = &out.Devices[i]
		}
		if out.Devices[i].Name == "cn02" && out.Devices[i].PanelPorts != nil {
			t.Errorf("a server with pairs: %+v", out.Devices[i])
		}
	}
	if panel == nil || panel.PanelPorts == nil || *panel.PanelPorts != 24 {
		t.Fatalf("the panel: %+v", panel)
	}
	found := false
	for _, c := range out.Cables {
		found = found || c.B != nil && c.B.Device == "pp01" && c.B.Port == "F1"
	}
	if !found {
		t.Errorf("the cable into the panel: %+v", out.Cables)
	}
	other := openStore(t)
	if res := run(t, other, out, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	if res := run(t, other, out, Options{Mode: "update"}); !res.Applied || res.Counts["device"] != nil && res.Counts["device"].Updated != 0 || res.Counts["cable"] != nil && res.Counts["cable"].Updated != 0 {
		t.Errorf("taken in again: %+v", res.Counts)
	}
	devs, _, err := other.ListDevices(ctx, other.Read(), store.DeviceFilter{Q: "pp01"})
	if err != nil || len(devs) != 1 || devs[0].PanelPorts == nil || *devs[0].PanelPorts != 24 {
		t.Fatalf("%+v %v", devs, err)
	}
	// A cable into a port that is none of the panel's pairs is a problem of its row.
	d = sample()
	d.Devices = append(d.Devices, Device{Name: "pp02", Kind: "patch_panel", PanelPorts: ptr(int64(2))})
	d.Cables = []Cable{{Kind: "fiber", A: End{"cn01", "eth0"}, B: &End{"pp02", "F3"}}}
	res := run(t, openStore(t), d, Options{Mode: "create"})
	if res.Applied || len(res.Problems) == 0 {
		t.Errorf("a port the panel does not have: %+v", res)
	}
}
