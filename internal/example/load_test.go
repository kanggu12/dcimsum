package example

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// A freshly loaded example has its graphs, its faults, and records that disagree with what is there.
func TestLoad(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, machines := world(t)
	err = st.Write(ctx, func(tx *sql.Tx) error {
		for _, d := range machines {
			in := d.DeviceInput
			in.Status, in.CollectEnabled, in.HeightU, in.Face, in.Bays, in.Bay, in.PDUPhases, in.SSHPort, in.BMCProtocol, in.BMCTLS = "active", true, 1, "front", 1, 1, 1, 22, "auto", "pin"
			if _, err := st.CreateDevice(ctx, tx, &in, false); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := st.ListDevices(ctx, st.Read(), store.DeviceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := w.Load(ctx, st, devices, now); err != nil {
		t.Fatal(err)
	}
	t.Logf("loaded %d devices in %s", len(devices), time.Since(now))
	issues, n, err := st.ListIssues(ctx, st.Read(), store.IssueFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, i := range issues {
		found[i.DeviceName] += i.Code + " "
	}
	// Each machine that is meant to have a fault has the one it is meant to have.
	for name, code := range map[string]string{fullDisk: "filesystem", deadService: "service", hung: "ssh", deadPSU: "psu", dyingDisk: "drive", lateClock: "clock", warmInlet: "inlet", lostGPU: "gpu_lost", hotGPU: "gpu_temp", narrowGPU: "gpu_link", rebuilding: "array", oldCert: "certificate"} {
		if !strings.Contains(found[name], code) {
			t.Errorf("%s has %q, not %s", name, found[name], code)
		}
	}
	if n > 30 {
		t.Errorf("%d faults in the example: %v", n, found)
	}
	for _, d := range devices {
		if d.Name != "gpu01" {
			continue
		}
		for _, hours := range []int64{24, 24 * 7} {
			g, err := st.DeviceGraph(ctx, st.Read(), d.ID, model.Millis(now.UnixMilli()-hours*3600_000), model.Millis(now.UnixMilli()), 300_000, []string{"cpu.busy", "gpu.temp"})
			if err != nil {
				t.Fatal(err)
			}
			if len(g.Lines) != 9 {
				t.Fatalf("%d lines over %d hours", len(g.Lines), hours)
			}
			empty := 0
			for _, v := range g.Lines[0].Avg {
				if v == nil {
					empty++
				}
			}
			// The last step may not have begun.
			if empty > 1 {
				t.Errorf("%d of %d points over %d hours are empty", empty, g.Count, hours)
			}
		}
	}
}
