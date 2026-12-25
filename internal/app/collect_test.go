package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/settings"
)

// --no-collect gives the API no collector, so that neither the schedule nor "collect now" reaches
// a device; without it there is one.
func TestNoCollect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	st, v := open(t, dir, filepath.Join(dir, "secret.key"))
	log := slog.New(slog.DiscardHandler)
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	ev := events.New()
	jm, err := jobs.New(ctx, st, ev, log)
	if err != nil {
		t.Fatal(err)
	}
	defer jm.Shutdown(context.Background())
	if c, scans, stop := startCollection(ctx, &config.Config{NoCollect: true}, st, v, nil, jm, ev, sc, nil, nil, log); c != nil || scans != nil {
		stop()
		t.Fatal("--no-collect started collection")
	}
	c, scans, stop := startCollection(ctx, &config.Config{}, st, v, nil, jm, ev, sc, nil, nil, log)
	defer stop()
	if c == nil || scans == nil {
		t.Fatal("no collector without --no-collect")
	}
}
