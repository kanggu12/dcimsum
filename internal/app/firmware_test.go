package app

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A server that is started on what an older one collected has the firmware of the devices without reading any of them
// again.
func TestFirmwareAfterAnUpgrade(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, dbFile)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Write(store.AsSystem(ctx, "test"), func(tx *sql.Tx) error {
		ctx := store.AsSystem(ctx, "test")
		id, err := st.CreateDevice(ctx, tx, &model.DeviceInput{Name: "cn1", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
			SSHPort: 22, BMCProtocol: "none", BMCTLS: "pin", Tags: model.Tags{}, RecordedManufacturer: "Dell", RecordedModel: "PowerEdge R760"}, false)
		if err != nil {
			return err
		}
		run, err := st.StartRun(ctx, tx, id, "ssh", "full", nil)
		if err != nil {
			return err
		}
		if err := st.FinishRun(ctx, tx, run, id, "ssh", &store.Observation{Facts: map[string]any{"bios.version": "2.14.1"}}, "ok", "", "", 10); err != nil {
			return err
		}
		// An older server had no such table.
		_, err = tx.Exec("DELETE FROM device_firmware")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// The one that only shows what there is has them as well.
	m := startIn(t, dir, storetest.URL(t, filepath.Join(dir, dbFile)), "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=", true)
	for end := time.Now().Add(40 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		v, err := st.FirmwareModels(ctx, st.Read(), store.FirmwareFilter{})
		if err != nil {
			t.Fatal(err)
		}
		if len(v) == 1 && v[0].Model == "PowerEdge R760" && len(v[0].Versions) == 1 && v[0].Versions[0].Version == "2.14.1" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the firmware is %+v", v)
		}
	}
	m.end(t)
}
