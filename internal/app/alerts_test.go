package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// A copy of a database opened with --no-collect has the channels of the server it was copied
// from, and does not tell everyone a second time.
func TestNoAlertsFromACopy(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	for noCollect, running := range map[bool]bool{true: false, false: true} {
		e, stop := startAlerts(ctx, &config.Config{NoCollect: noCollect, AllowThisHost: noCollect}, st, nil, nil, events.New(), sc, log)
		if e.Running() != running || e.ThisHost() != noCollect {
			t.Errorf("--no-collect=%v: running %v, this host %v", noCollect, e.Running(), e.ThisHost())
		}
		// Stopped twice, as the server does on its ways out.
		stop()
		stop()
	}
}
