package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// registerStorage declares what the data takes, and giving back to the disk what it does not.
func (s *Server) registerStorage(api huma.API) {
	st := op("getStorage", http.MethodGet, "/storage", admin, "What the data takes, by kind, and how fast it grows", "Backups")
	st.Description += " The kinds are looked at once a day, after what is over was deleted, and when measureStorage asks for it. Where the database is on a server, the disk and the backups are those of the dcimsum server that leads."
	huma.Register(api, st, func(ctx context.Context, _ *struct{}) (*struct{ Body model.Storage }, error) {
		out, err := s.storage(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body model.Storage }{Body: *out}, nil
	})

	ms := op("measureStorage", http.MethodPost, "/storage/measure", admin, "Look at what the data takes now", "Backups")
	ms.Description += " It holds up nobody, and takes about a second for each gigabyte of an SQLite database."
	huma.Register(api, ms, func(ctx context.Context, _ *struct{}) (*struct{ Body model.Storage }, error) {
		if err := s.store.MeasureStorage(ctx); err != nil {
			return nil, s.fail(ctx, err)
		}
		out, err := s.storage(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		return &struct{ Body model.Storage }{Body: *out}, nil
	})

	cs := op("compactStorage", http.MethodPost, "/storage/compact", admin, "Give what is free inside the database's file back to the disk", "Backups")
	cs.Description += " Only for SQLite. The file is written anew: pages go on being read, and what is stored meanwhile waits, for about ten seconds for each gigabyte. The answer comes when it is done; it goes on when whoever asked for it has gone, and getStorage says whether it is at work."
	huma.Register(api, cs, func(ctx context.Context, _ *struct{}) (*struct{ Body model.Storage }, error) {
		before, err := s.store.Storage(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		// Cut off half way it would have done nothing for all the time that it took.
		ctx = context.WithoutCancel(ctx)
		switch err := s.store.Compact(ctx); {
		case errors.Is(err, store.ErrNoFile):
			return nil, problem(http.StatusConflict, "not_running", "The database is on a server, which looks after its own files.")
		case errors.Is(err, store.ErrCompacting):
			return nil, problem(http.StatusConflict, "running", "The database is being compacted already.")
		case err != nil:
			return nil, s.fail(ctx, err)
		}
		out, err := s.storage(ctx)
		if err != nil {
			return nil, s.fail(ctx, err)
		}
		if _, err := s.change(ctx, func(*sql.Tx) (*edit, error) {
			return &edit{Action: "compact", Entity: "backup", Summary: megabytes(before.Bytes) + " → " + megabytes(out.Bytes)}, nil
		}); err != nil {
			return nil, err
		}
		return &struct{ Body model.Storage }{Body: *out}, nil
	})
}

// storage is what the data takes, with what the store does not know: the settings and the disk.
func (s *Server) storage(ctx context.Context) (*model.Storage, error) {
	out, err := s.store.Storage(ctx)
	if err != nil {
		return nil, err
	}
	for i := range out.Kinds {
		if k := &out.Kinds[i]; k.Setting != "" {
			k.KeepDays = int64(s.settings.Int(k.Setting, 0))
		}
	}
	if s.backups == nil {
		return out, nil
	}
	list, err := s.backups.List()
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		out.Backups++
		out.BackupBytes += b.Bytes
	}
	if all, free, err := store.Disk(s.backups.Data()); err == nil {
		out.DiskBytes, out.DiskFree = int64(all), int64(free)
		// What is added is in the file, when that is on this disk, and once more in each daily backup.
		times := int64(0)
		if out.CanCompact {
			times++
		}
		if s.settings.Bool("backup.enabled") && s.settings.Bool("backup.readings") {
			times += int64(s.settings.Int("backup.keep", 7))
		}
		if out.PerDay != nil && *out.PerDay > 0 && times > 0 {
			left := int64(free) / (*out.PerDay * times)
			out.DaysLeft = &left
		}
	}
	return out, nil
}

// megabytes writes a size for the audit log.
func megabytes(n int64) string { return strconv.FormatInt((n+1<<19)>>20, 10) + " MB" }
