package example

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A freshly loaded example has its graphs, its faults, and records that disagree with what is there.
func TestLoad(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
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
	for name, code := range map[string]string{fullDisk: "filesystem", deadService: "service", hung: "ssh", deadPSU: "psu", dyingDisk: "drive", lateClock: "clock", warmInlet: "inlet", lostGPU: "gpu_lost", hotGPU: "gpu_temp", narrowGPU: "gpu_link", rebuilding: "array", oldCert: "certificate", stoppedFan: "sensor", failedRAID: "drive", oldBattery: "raid_controller"} {
		if !strings.Contains(found[name], code) {
			t.Errorf("%s has %q, not %s", name, found[name], code)
		}
	}
	// The failed disk that the BMC tells of too is one fault, beside the array it is missing in.
	if found[failedRAID] != "drive array " && found[failedRAID] != "array drive " {
		t.Errorf("%s has %q", failedRAID, found[failedRAID])
	}
	t.Logf("%d faults", n)
	if n > 30 {
		t.Errorf("%d faults in the example: %v", n, found)
	}
	// A server that starts again looks at them all once more, and finds nothing else.
	if _, err := st.RecheckIssues(ctx); err != nil {
		t.Fatal(err)
	}
	if again, m, err := st.ListIssues(ctx, st.Read(), store.IssueFilter{}); err != nil || m != n {
		for _, i := range again {
			if !strings.Contains(found[i.DeviceName], i.Code+" ") {
				t.Errorf("a start of the server finds %s with %s", i.DeviceName, i.Code)
			}
		}
		t.Errorf("%d faults after a start, not %d: %v", m, n, err)
	}
	ids := map[string]int64{}
	for _, d := range devices {
		ids[d.Name] = d.ID
	}
	// The PDU measures what the machines in its outlets draw: at each of them half of what the
	// machine's BMC says, as the other half comes from the rack's other PDU.
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := st.CreateCable(ctx, tx, &model.CableInput{Kind: "power", Status: "connected", A: model.CableEnd{DeviceID: ids["cn001"], Port: "PSU1"}, B: &model.CableEnd{DeviceID: ids["pdu-a01-a"], Port: "1"}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	load, err := st.PDULoad(ctx, st.Read(), ids["pdu-a01-a"])
	if err != nil || load.MeasuredW == nil || len(load.Outlets) != 1 || load.Outlets[0].MeasuredW == nil || math.Abs(*load.Outlets[0].MeasuredW-*load.Outlets[0].PowerW/2) > 1 ||
		*load.MeasuredW < 900+*load.Outlets[0].MeasuredW || load.Outlets[0].State != "on" {
		b, _ := json.Marshal(load)
		t.Errorf("the PDU: %s %v", b, err)
	}
	// The storage servers have no cable on record and speak no LLDP: the switches' tables of MAC
	// addresses say where they are, each at its data port and its BMC.
	links, err := st.CableLinks(ctx, st.Read(), 0)
	if err != nil {
		t.Fatal(err)
	}
	byMAC := map[string]string{}
	for _, l := range links {
		if l.By == "mac" {
			byMAC[l.A.DeviceName+" "+l.A.Port] = l.B.DeviceName + " " + l.B.Port
		}
	}
	if len(byMAC) != 12 || byMAC["st01 eth0"] != "leaf-a07 Ethernet21" || byMAC["st06 bmc"] != "mgmt-sw Ethernet22" {
		t.Errorf("found by MAC address: %v", byMAC)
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

// With Later, Load stores what the machines say now, and Fill the weeks before: the same as when Load does both, less
// some readings in between.
func TestFill(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	w, machines := world(t)
	err = st.Write(ctx, func(tx *sql.Tx) error {
		in := machines[slices.IndexFunc(machines, func(d *model.Device) bool { return d.Name == "cn001" })].DeviceInput
		in.Status, in.CollectEnabled, in.HeightU, in.Face, in.Bays, in.Bay, in.PDUPhases, in.SSHPort, in.BMCProtocol, in.BMCTLS = "active", true, 1, "front", 1, 1, 1, 22, "auto", "pin"
		_, err := st.CreateDevice(ctx, tx, &in, false)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	devices, _, err := st.ListDevices(ctx, st.Read(), store.DeviceFilter{})
	if err != nil {
		t.Fatal(err)
	}
	var rested atomic.Bool
	w.Later(func() { rested.Store(true) })
	now := time.Now()
	hours := func() (n int) {
		t.Helper()
		g, err := st.DeviceGraph(ctx, st.Read(), devices[0].ID, model.Millis(now.Add(-13*24*time.Hour).UnixMilli()), model.Millis(now.UnixMilli()), 3600_000, []string{"cpu.busy"})
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range g.Lines {
			for _, v := range l.Avg {
				if v != nil {
					n++
				}
			}
		}
		return n
	}
	if err := w.Load(ctx, st, devices, now); err != nil {
		t.Fatal(err)
	}
	if d, err := st.GetDevice(ctx, st.Read(), devices[0].ID); err != nil || d.Observed.PowerWatts == nil {
		t.Fatalf("what it says now is not there: %+v %v", d, err)
	}
	if n := hours(); n > 1 {
		t.Errorf("%d hours are there before Fill", n)
	}
	if err := w.Fill(ctx, st, devices, now); err != nil {
		t.Fatal(err)
	}
	if !rested.Load() {
		t.Error("nothing else had its turn meanwhile")
	}
	if n := hours(); n < 13*24-1 {
		t.Errorf("%d hours of 13 days", n)
	}
	// The last day in the steps that a page asks for it in: a line with a gap between every two readings is drawn as dots.
	g, err := st.DeviceGraph(ctx, st.Read(), devices[0].ID, model.Millis(now.Add(-24*time.Hour).UnixMilli()), model.Millis(now.UnixMilli()), 300_000, []string{"cpu.busy"})
	if err != nil || len(g.Lines) != 1 {
		t.Fatalf("%+v %v", g, err)
	}
	gaps := 0
	for _, v := range g.Lines[0].Avg {
		if v == nil {
			gaps++
		}
	}
	if gaps > 5 {
		t.Errorf("%d of %d steps of the last day are empty", gaps, len(g.Lines[0].Avg))
	}
}
