// Package backup makes, lists, deletes and puts back copies of the database, kept as files in the
// backups folder of the data folder. The server makes one a day at the time an admin set and keeps
// as many of those as they set; one made by hand stays until someone deletes it.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
)

// Folder is the folder in the data folder that backups are kept in.
const Folder = "backups"

// stamp is the time in a backup's name, in UTC.
const stamp = "20060102-150405"

// names are the files this package makes and the only ones it lists, reads or deletes: whatever
// else is in the folder is someone's own.
var names = regexp.MustCompile(`^dcimsum-(auto-)?(light-)?(\d{8}-\d{6})(-\d+)?\.db$`)

// Backup is one copy of the database.
type Backup struct {
	Name  string    `json:"name"`
	At    time.Time `json:"at" doc:"When it was made."`
	Bytes int64     `json:"bytes"`
	// Automatic is set for one the server made by itself: those are the ones it deletes again.
	Automatic bool `json:"automatic"`
	// Light is one without the readings of the graphs.
	Light bool `json:"light" doc:"Whether it was made without the readings that the graphs are drawn of (setting backup.readings)."`
	// Server is filled in by who knows of the others.
	Server string `json:"server,omitempty" doc:"The server whose data folder it is in, by its name, where several work on one database."`
}

// parse reads a backup's name; ok is false for any other file's.
func parse(name string) (at time.Time, k Kind, ok bool) {
	m := names.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, Kind{}, false
	}
	at, err := time.Parse(stamp, m[3])
	return at, Kind{Auto: m[1] != "", Light: m[2] != ""}, err == nil
}

// Kind is which backup one is: Auto for the daily one, and Light for one without the readings of the
// graphs.
type Kind struct{ Auto, Light bool }

// Make writes a copy of the database into the backups folder of the data folder and gives back its
// path. It is named by the time; a second one in the same second takes the next free name, -2, -3
// and on, as a backup does not overwrite a file.
func Make(ctx context.Context, st *store.Store, data string, k Kind) (string, error) {
	dir := filepath.Join(data, Folder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Made by root for a server that runs as another user, the folder has to be that user's: its
	// own backups could not be written there otherwise.
	LikeOwner(dir, data)
	name := "dcimsum-"
	if k.Auto {
		name += "auto-"
	}
	var without []string
	if k.Light {
		name, without = name+"light-", store.Readings
	}
	base := filepath.Join(dir, name+time.Now().UTC().Format(stamp))
	dest := base + ".db"
	for n := 2; n < 1000; n++ {
		err := whole(ctx, st, dest, without)
		if err == nil {
			LikeOwner(dest, data)
			return dest, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		dest = fmt.Sprintf("%s-%d.db", base, n)
	}
	return "", fmt.Errorf("%s: %w", dest, fs.ErrExist)
}

// part is what a backup's name ends with until it is whole.
const part = ".part"

// whole writes a backup under its name only once it is whole and on the disk: a server that was
// killed, or a machine that lost power, would otherwise leave half a file that looks like one.
// Whoever makes dest has dest.part, which only one can make, so dest is not overwritten.
func whole(ctx context.Context, st *store.Store, dest string, without []string) error {
	if err := st.Backup(ctx, dest+part, without...); err != nil {
		return err
	}
	// Looked at with the .part made: another one could have finished dest before that.
	_, err := os.Lstat(dest)
	if err == nil {
		err = fs.ErrExist
	} else if errors.Is(err, fs.ErrNotExist) {
		err = toDisk(dest + part)
	}
	if err == nil {
		err = os.Rename(dest+part, dest)
	}
	if err != nil {
		os.Remove(dest + part)
	}
	return err
}

// toDisk waits until a file's content is on the disk.
func toDisk(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	err = f.Sync()
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// sweep deletes what is left of backups that were cut off more than a day ago; a younger one may
// still be being written, by the command beside the server.
func sweep(data string, now time.Time) {
	left, _ := filepath.Glob(filepath.Join(data, Folder, "dcimsum-*.db"+part))
	for _, path := range left {
		if _, _, ok := parse(strings.TrimSuffix(filepath.Base(path), part)); !ok {
			continue
		}
		if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && now.Sub(info.ModTime()) > 24*time.Hour {
			os.Remove(path)
		}
	}
}

// List is the backups in a data folder, the newest first.
func List(data string) ([]Backup, error) {
	entries, err := os.ReadDir(filepath.Join(data, Folder))
	if errors.Is(err, fs.ErrNotExist) {
		return []Backup{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []Backup{}
	for _, e := range entries {
		at, k, ok := parse(e.Name())
		// A link or a folder of such a name is not one of ours.
		if !ok || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			// Deleted since the folder was read.
			continue
		}
		out = append(out, Backup{Name: e.Name(), At: at, Bytes: info.Size(), Automatic: k.Auto, Light: k.Light})
	}
	slices.SortFunc(out, func(a, b Backup) int {
		if c := b.At.Compare(a.At); c != 0 {
			return c
		}
		return strings.Compare(b.Name, a.Name)
	})
	return out, nil
}

// find is a backup by its name, or ErrNotFound: only a name that List gives, so that no name from
// a request reaches another file.
func find(data, name string) (Backup, string, error) {
	if _, _, ok := parse(name); !ok {
		return Backup{}, "", store.ErrNotFound
	}
	list, err := List(data)
	if err != nil {
		return Backup{}, "", err
	}
	for _, f := range list {
		if f.Name == name {
			return f, filepath.Join(data, Folder, name), nil
		}
	}
	return Backup{}, "", store.ErrNotFound
}

// Keeper is a server's backups: one at a time is made, and the daily one when it is due.
type Keeper struct {
	st   *store.Store
	data string
	// flags are what a command on the server takes to work on this data, for the one that restores.
	flags    string
	settings *settings.Cache
	log      *slog.Logger
	// made is told of each backup made or deleted, for open pages.
	made func()
	mu   sync.Mutex
	// failed is why the last automatic one was not made, and when that was.
	looked   atomic.Bool
	failMu   sync.Mutex
	failed   string
	failedAt time.Time
}

// NewKeeper keeps the backups of a data folder. flags are those of a command on the server that works on
// the same data, and made is called after each change of them.
func NewKeeper(st *store.Store, data, flags string, sc *settings.Cache, log *slog.Logger, made func()) *Keeper {
	return &Keeper{st: st, data: data, flags: flags, settings: sc, log: log, made: made}
}

// Flags are the flags of a command on the server that works on the same data.
func (k *Keeper) Flags() string { return k.flags }

// Make makes a backup now, behind one that is being made.
func (k *Keeper) Make(ctx context.Context, kind Kind) (Backup, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	path, err := Make(ctx, k.st, k.data, kind)
	if err != nil {
		return Backup{}, err
	}
	defer k.made()
	f, _, err := find(k.data, filepath.Base(path))
	return f, err
}

// Data is the data folder.
func (k *Keeper) Data() string { return k.data }

// Folder is the folder the backups are in.
func (k *Keeper) Folder() string { return filepath.Join(k.data, Folder) }

// List is the backups there are, the newest first.
func (k *Keeper) List() ([]Backup, error) { return List(k.data) }

// Has is whether there is a backup of this name.
func (k *Keeper) Has(name string) bool {
	_, _, err := find(k.data, name)
	return err == nil
}

// Open opens a backup for reading.
func (k *Keeper) Open(name string) (Backup, *os.File, error) {
	f, path, err := find(k.data, name)
	if err != nil {
		return Backup{}, nil, err
	}
	r, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		err = store.ErrNotFound
	}
	return f, r, err
}

// Delete deletes a backup.
func (k *Keeper) Delete(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	_, path, err := find(k.data, name)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	k.made()
	return nil
}

// Status is when the next automatic backup is due, zero when they are off, and why the last one
// was not made, if it was not.
func (k *Keeper) Status() (next time.Time, failed string, failedAt time.Time) {
	if k.settings.Bool("backup.enabled") {
		next = k.slot(time.Now()).next
	}
	k.failMu.Lock()
	defer k.failMu.Unlock()
	return next, k.failed, k.failedAt
}

// Known is whether Status says how the backups are: not before the first look after a start, which makes one
// that is due and may take a while.
func (k *Keeper) Known() bool { return !k.settings.Bool("backup.enabled") || k.looked.Load() }

// slots are the times of the daily backup around a moment: the last one it was due and the next.
type slots struct{ last, next time.Time }

// slot is the slots around now, at the time of day set, in the installation's time zone.
func (k *Keeper) slot(now time.Time) slots {
	zone, err := time.LoadLocation(k.settings.String("install.timezone"))
	if err != nil {
		zone = time.UTC
	}
	at, err := time.Parse("15:04", k.settings.String("backup.time"))
	if err != nil {
		at = time.Date(0, 1, 1, 3, 0, 0, 0, time.UTC)
	}
	local := now.In(zone)
	on := func(days int) time.Time {
		// By the calendar and not by 24 hours: a day of a clock change has 23 or 25.
		return time.Date(local.Year(), local.Month(), local.Day()+days, at.Hour(), at.Minute(), 0, 0, zone)
	}
	if today := on(0); !now.Before(today) {
		return slots{last: today, next: on(1)}
	}
	return slots{last: on(-1), next: on(0)}
}

// due tells whether the daily backup is to be made now: the last time it was due has passed and no
// automatic one was made since. That also makes up for a server that was off at the time. An
// installation younger than that time has nothing to make up for.
func (k *Keeper) due(now, installed time.Time, files []Backup) bool {
	last := k.slot(now).last
	// Installed much later than now, it was set up while the clock was ahead: that says nothing. A
	// little later it was set up a moment ago, or by another server, whose clock is not quite this one's.
	if installed.IsZero() || installed.After(last) && !installed.After(now.Add(time.Hour)) {
		return false
	}
	for _, f := range files {
		// One from the future was made while the clock was wrong and says nothing of today.
		if f.Automatic && !f.At.Before(last.Truncate(time.Second)) && !f.At.After(now) {
			return false
		}
	}
	return true
}

// retryAfter is how long a failed automatic backup waits before it is tried again.
const retryAfter = time.Hour

// Run makes the daily backup when it is due, until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := k.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			k.log.Warn("the automatic backup was not made", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Tick makes the daily backup if it is due at now, and deletes the automatic ones past the number
// kept.
func (k *Keeper) Tick(ctx context.Context, now time.Time) error {
	if !k.settings.Bool("backup.enabled") {
		return nil
	}
	k.failMu.Lock()
	wait := !k.failedAt.IsZero() && now.Sub(k.failedAt) < retryAfter && now.Sub(k.failedAt) >= 0
	k.failMu.Unlock()
	if wait {
		return nil
	}
	err := k.daily(ctx, now)
	k.failMu.Lock()
	defer k.failMu.Unlock()
	if err == nil || ctx.Err() == nil {
		defer k.looked.Store(true)
	}
	if err == nil {
		k.failed, k.failedAt = "", time.Time{}
	} else if ctx.Err() == nil {
		k.failed, k.failedAt = err.Error(), now
	}
	return err
}

func (k *Keeper) daily(ctx context.Context, now time.Time) error {
	files, err := List(k.data)
	if err != nil {
		return err
	}
	at, err := k.st.InstalledAt(ctx, k.st.Read())
	if err != nil {
		return err
	}
	installed := time.Time{}
	if at != nil {
		installed = at.Time()
	}
	if !k.due(now, installed, files) {
		return nil
	}
	f, err := k.Make(ctx, Kind{Auto: true, Light: !k.settings.Bool("backup.readings")})
	if err != nil {
		return err
	}
	k.log.Info("backup made", "file", f.Name, "bytes", f.Bytes)
	sweep(k.data, now)
	return k.prune()
}

// prune deletes the oldest automatic backups past the number kept. One made by hand is never
// among them, and never counted.
func (k *Keeper) prune() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	files, err := List(k.data)
	if err != nil {
		return err
	}
	keep := k.settings.Int("backup.keep", 7)
	for _, f := range files {
		if !f.Automatic {
			continue
		}
		if keep--; keep >= 0 {
			continue
		}
		if err := os.Remove(filepath.Join(k.data, Folder, f.Name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		k.made()
	}
	return nil
}

// Restored is what a restore did.
type Restored struct {
	// Before is where the database that was there went, or a backup of it when it is on a server;
	// empty when there was none.
	Before string
	// Devices is how many devices the database put back has.
	Devices int64
}

// Restore puts a backup in the place of the data folder's database. The caller holds the data
// folder's lock, so no server uses it. The backup is read whole and checked first; the database
// that was there is kept beside the new one under another name. At every moment there is a whole
// dcimsum.db, the old one or the new: a server started after a restore that was cut off never
// finds an empty place and starts an installation over.
//
// dst is where the database is (app.Database). That of a server gets the backup's rows in the place
// of its own in one transaction, so it too is the old one or the new, and a backup is made of what
// it had.
func Restore(ctx context.Context, src, data, dst, actor string) (*Restored, error) {
	in, err := os.Open(src)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	if info, err := in.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", src)
	} else if have, err := os.Stat(dst); err == nil && os.SameFile(info, have) {
		return nil, errors.New("that is the database in use, not a copy of it")
	}
	// Only a whole copy takes the database's place: a disk that fills here leaves the old one.
	fresh := filepath.Join(data, "dcimsum.db.restoring")
	if err := os.Remove(fresh); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := copyFile(in, fresh); err != nil {
		return nil, err
	}
	drop := func() {
		for _, ext := range []string{"", "-wal", "-shm", "-journal"} {
			os.Remove(fresh + ext)
		}
	}
	defer drop()
	out := &Restored{}
	if err := ready(ctx, fresh, src, dst, actor, out); err != nil {
		return nil, err
	}
	if store.KindOf(dst) != store.SQLite {
		if err := intoServer(ctx, fresh, src, data, dst, actor, out); err != nil {
			return nil, err
		}
		return out, nil
	}
	// Closed, the copy is one file again: anything still beside it would be lost with the rename.
	if info, err := os.Stat(fresh + "-wal"); err == nil && info.Size() > 0 {
		return nil, fmt.Errorf("%s-wal was left behind; nothing was changed", fresh)
	}
	LikeOwner(fresh, data)

	if _, err := os.Stat(dst); err == nil {
		settle(ctx, dst)
		before := dst + ".before-" + time.Now().UTC().Format(stamp)
		// The same file under a second name, so that the first name is never without one.
		if err := os.Link(dst, before); errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("%s is there already", before)
		} else if err != nil {
			// A file system without links: a copy.
			old, err := os.Open(dst)
			if err != nil {
				return nil, err
			}
			err = copyFile(old, before)
			old.Close()
			if err != nil {
				return nil, err
			}
		}
		LikeOwner(before, data)
		// What SQLite keeps beside the old file belongs to it: beside the new one it would be
		// read as the new one's last changes.
		for _, ext := range []string{"-wal", "-shm"} {
			if err := os.Rename(dst+ext, before+ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, err
			}
		}
		out.Before = before
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := os.Rename(fresh, dst); err != nil {
		return nil, err
	}
	return out, nil
}

// intoServer puts the copy of a backup at path into the database of a server.
func intoServer(ctx context.Context, path, src, data, address, actor string, out *Restored) error {
	// The copy is this function's alone: one of an older version is brought up to date in it, which
	// the server would do with the file itself.
	from, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	defer from.Close()
	st, err := store.OpenAsIs(ctx, address)
	if err != nil {
		return err
	}
	defer st.Close()
	// No server of dcimsum works on it from here to the end.
	release, err := st.Alone(ctx)
	if err != nil {
		return err
	}
	defer func() { release() }()
	if n, err := st.SchemaVersion(ctx); err != nil {
		return err
	} else if n == 0 {
		// Its tables are made here, and then it is held as one that has them.
		if err := st.Migrate(ctx); err != nil {
			return err
		}
		release()
		if release, err = st.Alone(ctx); err != nil {
			release = func() {}
			return err
		}
	} else if err := st.Migrate(ctx); err != nil {
		return err
	}
	if n, err := st.CountUsers(ctx, st.Read()); err != nil {
		return err
	} else if n > 0 {
		if out.Before, err = Make(ctx, st, data, Kind{}); err != nil {
			return fmt.Errorf("making a backup of what is there: %w", err)
		}
	}
	return st.Replace(ctx, from, restoredEntry(src, actor))
}

// restoredEntry is what the audit log says of a restore.
func restoredEntry(src, actor string) *model.AuditEntry {
	return &model.AuditEntry{Action: "backup.restore", Entity: "backup", Summary: filepath.Base(src), Actor: actor}
}

// ready checks that the copy at path is a whole dcimsum database that this version can open, and
// signs everyone out in it: a session someone has ended since the backup was made would count
// again.
func ready(ctx context.Context, path, src, dst, actor string, out *Restored) error {
	head := make([]byte, 16)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	_, err = f.Read(head)
	f.Close()
	if err != nil || string(head) != "SQLite format 3\x00" {
		return fmt.Errorf("%s is not a dcimsum backup", src)
	}
	st, err := store.OpenAsIs(ctx, path)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Whole(ctx); err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	n, err := st.CheckBackup(ctx)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	out.Devices = n
	if store.KindOf(dst) != store.SQLite {
		// Said in the database it goes into (see Replace).
		return nil
	}
	// Also in one of an older version, which the server brings up to date when it starts: the two
	// tables that this writes into are the same in all of them.
	return st.SignOutRestored(ctx, restoredEntry(src, actor))
}

// settle brings the changes SQLite keeps beside a database into it, so that the one file is the
// whole of it. A database that does not open (it may be why a backup is put back) is left as it is,
// and what is beside it is kept with it.
func settle(ctx context.Context, path string) {
	st, err := store.OpenAsIs(ctx, path)
	if err != nil {
		return
	}
	st.Settle(ctx)
	st.Close()
}

// copyFile writes what in holds to a new file only its owner reads, down to the disk.
func copyFile(in *os.File, dest string) error {
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.ReadFrom(in)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(dest)
	}
	return err
}
