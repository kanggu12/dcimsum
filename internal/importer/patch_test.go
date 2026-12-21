package importer

import (
	"bytes"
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

// A list of devices written as a sheet has the panel's pairs in a column that reads back under its
// own name, in both forms; a sheet of people's words is read as well.
func TestPanelPortsInSheets(t *testing.T) {
	ctx := context.Background()
	s := openStore(t)
	d := sample()
	d.Devices = append(d.Devices, Device{Name: "pp01", Kind: "patch_panel", PanelPorts: ptr(int64(24))})
	if res := run(t, s, d, Options{Mode: "create"}); !res.Applied {
		t.Fatalf("%+v", res.Problems)
	}
	devs, _, err := s.ListDevices(ctx, s.Read(), store.DeviceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"csv", "xlsx"} {
		var b bytes.Buffer
		if err := WriteDevices(&b, format, devs, nil); err != nil {
			t.Fatal(err)
		}
		tab, err := ReadTable(ctx, "devices."+format, b.Bytes(), "")
		if err != nil {
			t.Fatal(err)
		}
		m := GuessMapping(tab.Columns)
		if c, ok := m["panel_ports"]; !ok || tab.Columns[c] != "panel_ports" {
			t.Fatalf("%s: the pairs are read from %v", format, m)
		}
		back, problems := FromTable(tab, m, Place{})
		if len(problems) > 0 {
			t.Fatalf("%s: %+v", format, problems)
		}
		for _, v := range back.Devices {
			switch {
			case v.Name == "pp01" && (v.PanelPorts == nil || *v.PanelPorts != 24 || !v.Has["panel_ports"]):
				t.Errorf("%s: the panel came back as %+v", format, v)
			case v.Name != "pp01" && (v.PanelPorts != nil || v.Has["panel_ports"]):
				t.Errorf("%s: %s came back with pairs", format, v.Name)
			}
		}
	}
	// The words of a person's sheet: 0 is a device that is no panel, and a word is no number.
	tab, err := ReadTable(ctx, "panels.csv", []byte("이름,종류,짝 포트 수\npp-a,패치 패널,48\ncn-a,서버,0\npp-b,패치 패널,many\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	back, problems := FromTable(tab, GuessMapping(tab.Columns), Place{})
	if len(back.Devices) != 3 || back.Devices[0].PanelPorts == nil || *back.Devices[0].PanelPorts != 48 || back.Devices[0].Kind != "patch_panel" ||
		back.Devices[1].Has["panel_ports"] || back.Devices[2].Has["panel_ports"] {
		t.Errorf("%+v", back.Devices)
	}
	if len(problems) != 1 || problems[0].Field != "panel_ports" || problems[0].Key != "row 4" {
		t.Errorf("%+v", problems)
	}
}
