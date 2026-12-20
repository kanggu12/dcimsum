package app

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A server started with its clock years ahead (a dead battery, a wrong date set by hand) keeps
// its history: the retention is counted back from the last thing that was stored. Also when a
// crash left a run open, which the start ends at the time the clock has now.
func TestClockAheadKeepsHistory(t *testing.T) {
	for _, crashed := range []bool{false, true} {
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		st, err := store.Open(ctx, storetest.Where(t, filepath.Join(dir, dbFile)))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		// Seen from the clock of now, these are from five years ago, a month apart, and one from
		// three years before them.
		last := time.Now().Add(-5 * 365 * 24 * time.Hour)
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			for _, at := range []time.Time{last, last.Add(-30 * 24 * time.Hour), last.Add(-3 * 365 * 24 * time.Hour)} {
				if _, err := tx.Exec("INSERT INTO audit (at, actor, action, entity, summary) VALUES (?, 'a', 'login', 'user', 'a')", at.UnixMilli()); err != nil {
					return err
				}
			}
			if !crashed {
				return nil
			}
			id, err := st.CreateDevice(ctx, tx, &model.DeviceInput{Name: "a", Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
				SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", CollectEnabled: true, Tags: model.Tags{}}, false)
			if err != nil {
				return err
			}
			_, err = tx.Exec("INSERT INTO runs (device_id, source, started_at) VALUES (?, 'ssh', ?)", id, last.UnixMilli())
			return err
		}); err != nil {
			t.Fatal(err)
		}
		ended := make(chan error, 1)
		go func() {
			ended <- Run(ctx, &config.Config{Data: dir, DatabaseURL: storetest.URL(t, filepath.Join(dir, dbFile)), Listen: "127.0.0.1:0", NoCollect: true}, slog.New(slog.DiscardHandler), io.Discard)
		}()
		count := func() (n int) {
			st.Read().QueryRow("SELECT count(*) FROM audit WHERE actor = 'a'").Scan(&n)
			return n
		}
		// The oldest goes, past the two years that are kept; the other two stay.
		for range 100 {
			if count() < 3 {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if n := count(); n != 2 {
			t.Errorf("a run left open %v: %d entries left, want 2", crashed, n)
		}
		cancel()
		if err := <-ended; err != nil {
			t.Errorf("the server ended with %v", err)
		}
	}
}
