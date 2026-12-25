package app

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A server that is started again after some minutes, or that leads in the place of another, does not say of its gateways
// that they are away before they could have come back: whoever is on duty would be called for each of them.
func TestStartedAgainWithGateways(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, dbFile)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ago := model.Now() - 10*60*1000
	if err := st.Write(store.AsSystem(ctx, "test"), func(tx *sql.Tx) error {
		ctx := store.AsSystem(ctx, "test")
		g, err := st.CreateGateway(ctx, tx, &model.GatewayInput{Name: "Busan"})
		if err != nil {
			return err
		}
		path, err := st.CreateAccessPath(ctx, tx, &model.AccessPathInput{Name: "Busan", GatewayID: &g})
		if err != nil {
			return err
		}
		host := "10.20.0.4"
		if _, err := st.CreateDevice(ctx, tx, &model.DeviceInput{Name: "far-1", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
			SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", HostIP: &host, AccessPathID: &path, CollectEnabled: true, Tags: model.Tags{}}, false); err != nil {
			return err
		}
		// As a server leaves it that is stopped while it is connected.
		if err := st.NoteGateway(ctx, tx, g, &store.GatewayState{SeenAt: &ago, LostAt: &ago, LostWhy: model.GatewayServer}); err != nil {
			return err
		}
		// Something else that the same look finds, to know that it was made.
		site, err := st.CreateSite(ctx, tx, &model.SiteInput{Name: "Seoul"})
		if err != nil {
			return err
		}
		room, err := st.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall A", WidthMM: 9000, DepthMM: 9000, TileMM: 600})
		if err != nil {
			return err
		}
		_, err = st.CreateSpare(ctx, tx, &model.SpareInput{RoomID: room, Name: "Fan", Minimum: 2})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	open := func(code string) (n int) {
		if err := st.Read().QueryRowContext(ctx, "SELECT count(*) FROM issues WHERE closed_at IS NULL AND code = ?", code).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	// looked waits for a server's first look, by the number of issues of the other kind that it leaves.
	looked := func(want int) {
		t.Helper()
		for end := time.Now().Add(40 * time.Second); open(health.SpareLow) != want; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("nothing is looked for")
			}
		}
		if open(health.GatewayOffline) != 0 {
			t.Error("a gateway is said to be away the moment that a server begins to lead")
		}
	}
	where := storetest.URL(t, filepath.Join(dir, dbFile))
	key := "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	one := startIn(t, dir, where, key, false)
	looked(1)
	if !storetest.Server() {
		one.end(t)
		return
	}
	// The next one that leads begins to count too. It waits its turn while the first one is there.
	another := startIn(t, t.TempDir(), where, key, false)
	another.becomes(t, "ok", 200)
	if err := st.Write(ctx, func(tx *sql.Tx) error { _, err := tx.Exec("UPDATE spares SET quantity = 2"); return err }); err != nil {
		t.Fatal(err)
	}
	one.end(t)
	looked(0)
	another.end(t)
}
