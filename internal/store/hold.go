package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"time"
)

// Several servers of dcimsum may be started on one database of a server, so that one takes over
// when another is gone. Only one of them works at a time: the one that holds the database. A lock
// of the database's own says which that is, on a connection kept for it, and the database lets go
// of it by itself when the connection ends, however that came about.
//
// A lock that went with its connection is not enough to keep two from writing: the one that had it
// may not know yet. So the one that takes the database writes its mark in the row that every write
// begins with (see Write), and from then on no other one's write goes through.

var (
	// ErrHeld is Hold's answer while another program holds the database.
	ErrHeld = errors.New("another dcimsum is at work on this database")
	// ErrLost is the answer to a write after another program took the database over.
	ErrLost = errors.New("another dcimsum has taken this database over")
)

// Held is the hold on a database.
type Held struct {
	s *Store
	// mark is in the writer's row for as long as nobody else took the database.
	mark string
	conn *sql.Conn
	lost chan struct{}
	once sync.Once
	stop context.CancelFunc
	done sync.WaitGroup
}

// beat is how often the connection that holds the database is asked whether it still is there, and
// beatWait how long it has to answer.
const (
	beat     = 3 * time.Second
	beatWait = 10 * time.Second
)

// Hold takes the database for this program, or says ErrHeld. Writes of this Store then go through
// only for as long as nobody else took it. An SQLite file is held by its data folder's lock and not
// by this.
func (s *Store) Hold(ctx context.Context) (*Held, error) {
	conn, err := s.holding(ctx)
	if err != nil {
		return nil, err
	}
	h := &Held{s: s, mark: rand.Text(), conn: conn, lost: make(chan struct{})}
	_, begun, err := s.serverSchema(ctx, conn)
	if err == nil && begun {
		err = h.Mark(ctx)
	}
	if err != nil {
		drop(conn)
		return nil, err
	}
	var watch context.Context
	watch, h.stop = context.WithCancel(context.Background())
	h.done.Add(1)
	go h.watch(watch)
	return h, nil
}

// Mark makes this the one whose writes go through. Hold does it for a database that is there, and
// whoever makes the tables of a new one does it after that.
func (h *Held) Mark(ctx context.Context) error {
	_, err := h.s.w.ExecContext(ctx, "INSERT INTO meta (key, value) VALUES ('writer', ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value", h.mark)
	if err == nil {
		h.s.held.Store(h)
	}
	return err
}

// Lost is closed when another program has taken the database over: this one has to end.
func (h *Held) Lost() <-chan struct{} { return h.lost }

func (h *Held) lose() { h.once.Do(func() { close(h.lost) }) }

// Release lets go of the database.
func (h *Held) Release() {
	h.stop()
	h.done.Wait()
	if h.conn != nil {
		drop(h.conn)
	}
	h.s.held.CompareAndSwap(h, nil)
}

// watch asks the connection whether it is there, and takes the database again when it is not: a
// database that was started anew has forgotten its locks, and whoever had it goes on, unless
// another was faster.
func (h *Held) watch(ctx context.Context) {
	defer h.done.Done()
	t := time.NewTicker(beat)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-h.lost:
			return
		case <-t.C:
		}
		wait, cancel := context.WithTimeout(ctx, beatWait)
		h.look(wait)
		cancel()
	}
}

// look is one round of watch.
func (h *Held) look(ctx context.Context) {
	if h.s.held.Load() != h {
		// The tables of a new database are being made, and nobody's mark is in it yet. MySQL ends a
		// connection that asks nothing, and the lock with it.
		if h.conn != nil {
			_ = h.conn.PingContext(ctx)
		}
		return
	}
	const whose = "SELECT value FROM meta WHERE key = 'writer'"
	var mark string
	if h.conn != nil {
		err := h.conn.QueryRowContext(ctx, whose).Scan(&mark)
		switch {
		case err == nil && mark != h.mark:
			h.lose()
			return
		case err == nil, ctx.Err() == context.Canceled:
			return
		case h.conn.PingContext(ctx) == nil:
			// The connection is there, and it was the question that failed.
			return
		}
		drop(h.conn)
		h.conn = nil
	}
	// What the lock says now is no answer by itself: the database may still keep the one of the
	// connection that is gone. Whose mark is in the row is.
	if err := h.s.r.QueryRowContext(ctx, whose).Scan(&mark); err != nil {
		return
	}
	if mark != h.mark {
		h.lose()
		return
	}
	if conn, err := h.s.holding(ctx); err == nil {
		h.conn = conn
	}
}

// holding is a connection that has the lock of the one that works.
func (s *Store) holding(ctx context.Context) (*sql.Conn, error) {
	// Out of the pool until it is dropped: the pool closes none that is in use.
	conn, err := s.r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	err = s.lock(ctx, conn, "serve", 0)
	if err == nil && s.kind != Postgres {
		// A machine that is gone without a word is noticed by its silence, in as long as the watch
		// needs to find out from its side.
		_, err = conn.ExecContext(ctx, "SET SESSION wait_timeout = 30")
	}
	if err != nil {
		drop(conn)
		return nil, err
	}
	return conn, nil
}

// drop ends a connection, with the locks it has, instead of giving it back to the pool.
func drop(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// lock takes a lock of the database's own on a connection, one for each purpose, and waits for it
// for so many seconds.
func (s *Store) lock(ctx context.Context, conn *sql.Conn, purpose string, seconds int) error {
	var got sql.NullBool
	if s.kind == Postgres {
		for end := time.Now().Add(time.Duration(seconds) * time.Second); ; {
			if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock(hashtext(current_schema()), hashtext(?))", "dcimsum "+purpose).Scan(&got); err != nil {
				return err
			}
			if got.Bool || time.Now().After(end) {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	} else if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(concat('dcimsum-', ?, '-', left(sha2(database(), 256), 32)), ?)", purpose, seconds).Scan(&got); err != nil {
		return err
	}
	if !got.Bool {
		return ErrHeld
	}
	return nil
}

func (s *Store) unlock(ctx context.Context, conn *sql.Conn, purpose string) {
	var got sql.NullBool
	if s.kind == Postgres {
		_ = conn.QueryRowContext(ctx, "SELECT pg_advisory_unlock(hashtext(current_schema()), hashtext(?))", "dcimsum "+purpose).Scan(&got)
		return
	}
	_ = conn.QueryRowContext(ctx, "SELECT RELEASE_LOCK(concat('dcimsum-', ?, '-', left(sha2(database(), 256), 32)))", purpose).Scan(&got)
}
