package app

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/dcimsum/internal/backup"
	"github.com/kanggu12/dcimsum/internal/config"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
)

// watchEvery is how often the issues are looked for that are of no single device: of racks, of rooms and of the
// installation, dcimsum's own among them.
const watchEvery = time.Minute

// watchSite looks for them until ctx ends, and puts the next one in place of each maintenance window that comes every
// week and is over.
func watchSite(ctx context.Context, c *config.Config, st *store.Store, keeper *backup.Keeper, ev *events.Broker, log *slog.Logger) {
	tick := time.NewTicker(watchEvery)
	defer tick.Stop()
	for {
		if err := rollQuiet(ctx, st, ev); err != nil && ctx.Err() == nil {
			log.Warn("putting the next maintenance windows of the week in place", "error", err)
		}
		changed, err := st.Rewatch(ctx, ownState(c, keeper))
		if err != nil && ctx.Err() == nil {
			log.Warn("looking for issues of racks, rooms and dcimsum itself", "error", err)
		}
		if changed {
			ev.Changed("issue", 0)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// rollQuiet takes its turn to write only when there is one.
func rollQuiet(ctx context.Context, st *store.Store, ev *events.Broker) error {
	now := model.Now()
	if due, err := st.HasQuietToRoll(ctx, now); err != nil || !due {
		return err
	}
	err := st.Write(ctx, func(tx *sql.Tx) error { _, err := st.RollQuietTimes(ctx, tx, now); return err })
	if err == nil {
		ev.Changed("quiet_time", 0)
	}
	return err
}

// ownState is what this server knows of itself: whether its backups are made, and what room there is for its data.
func ownState(c *config.Config, keeper *backup.Keeper) store.Watched {
	w := store.Watched{DiskRoom: ownDisk(c)}
	// Asked in this order, as it may get to know in between.
	w.BackupUnknown = !keeper.Known()
	_, w.BackupError, _ = keeper.Status()
	return w
}

// tellDisk has the server that leads know what room this one has, once a minute until ctx ends.
func tellDisk(ctx context.Context, c *config.Config, m *store.Member, log *slog.Logger) {
	for {
		if err := m.TellDisk(ctx, ownDisk(c)); err != nil && ctx.Err() == nil {
			log.Debug("telling how full the disk is", "error", err)
		}
		if !pause(ctx, watchEvery) {
			return
		}
	}
}

func ownDisk(c *config.Config) store.DiskRoom {
	w := store.DiskRoom{Server: serverName()}
	if made, err := backup.List(c.Data); err == nil && len(made) > 0 {
		// The next one takes about as much.
		w.BackupSize = float64(made[0].Bytes)
	}
	// The backups may be on a disk of their own: the fuller one counts, and for the next backup theirs.
	for _, dir := range []string{c.Data, filepath.Join(c.Data, backup.Folder)} {
		var fs unix.Statfs_t
		if err := unix.Statfs(dir, &fs); err != nil || fs.Blocks == 0 {
			continue
		}
		// As df has it: of what this program can have, without the part kept for root.
		used, free := float64(fs.Blocks-fs.Bfree), float64(fs.Bavail)
		w.DiskUsed, w.DiskFree = max(w.DiskUsed, 100*used/max(used+free, 1)), free*float64(fs.Bsize)
	}
	return w
}
