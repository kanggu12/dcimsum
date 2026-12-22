package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Writes to the database of a server go one after the other, whichever program of dcimsum makes
// them: each begins by changing the row 'writes' of the table meta. A lock on the row alone would do
// on one server, but where the database is kept on several and each takes writes (Galera), a lock is
// known to its own server only, and a change is what the servers compare.
//
// The row's name has the number of the schema in it. A server of dcimsum that is upgraded gives it
// another name, and from then on no write of an older one goes through.

// ErrOutdated is the answer to a write after a newer dcimsum has brought the database up to its schema.
var ErrOutdated = errors.New("a newer dcimsum has brought this database up to date for itself")

// ErrLost is the answer to a write of the leader's work after another server has become the leader.
var ErrLost = errors.New("another dcimsum does this now")

// writesRow is the key of the row for a schema.
func writesRow(schema int) string { return fmt.Sprintf("writes:%d", schema) }

// newest notes the number of the last migration this program knows.
func (s *Store) newest() error {
	ms, err := loadMigrations(s.folder())
	if err != nil {
		return err
	}
	s.schema, s.outdated = ms[len(ms)-1].n, make(chan struct{})
	return nil
}

// Outdated is closed once a newer dcimsum has brought the database up to its schema: this one can
// store nothing more in it. For an SQLite file it is nil, which is never closed.
func (s *Store) Outdated() <-chan struct{} { return s.outdated }

const (
	// turns is how often a write that another node of the cluster was faster than begins again.
	turns = 10
	// turnWait is how long a write waits for its turn while others are at theirs, as that of a large
	// import at another server is. At one server they wait without an end.
	turnWait = 10 * time.Minute
)

// turn begins a write once it is this program's turn.
func (s *Store) turn(ctx context.Context) (*sql.Tx, error) {
	end := time.Now().Add(turnWait)
	for n := 1; ; n++ {
		tx, err := s.w.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		if err = s.take(ctx, tx); err == nil {
			return tx, nil
		}
		tx.Rollback()
		// Nothing of the write itself has run yet, so it can begin again without having done
		// anything twice.
		if !conflict(err) {
			if Locked(err) && ctx.Err() == nil && time.Now().Before(end) {
				n = 0
				continue
			}
			return nil, err
		}
		if n >= turns {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(n) * 10 * time.Millisecond):
		}
	}
}

// conflict is whether err is one of two transactions being undone for the other.
func conflict(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && (me.Number == 1213 || me.Number == 3101)
}

// take is the first change of a write.
func (s *Store) take(ctx context.Context, tx *sql.Tx) error {
	if s.galera {
		// The change goes to every node now and not with the commit, and holds the row on all of them
		// until then.
		if _, err := tx.ExecContext(ctx, "SET SESSION wsrep_trx_fragment_unit = 'statements', wsrep_trx_fragment_size = 1"); err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, "UPDATE meta SET value = CAST(CAST(value AS INTEGER) + 1 AS TEXT) WHERE key = ?", writesRow(s.schema))
	if s.galera {
		if _, off := tx.ExecContext(ctx, "SET SESSION wsrep_trx_fragment_size = 0"); err == nil {
			err = off
		}
	}
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return s.turnedAway(ctx, tx)
	}
	return s.stillLeads(ctx, tx)
}

// turnedAway says why the row is not there.
func (s *Store) turnedAway(ctx context.Context, tx *sql.Tx) error {
	have, _, err := s.serverSchema(ctx, tx)
	switch {
	case err != nil:
		return err
	case have < s.schema:
		// A command on a database that no server of this version has been started on.
		return fmt.Errorf("the database is at schema %d and this dcimsum at schema %d; the server of this version brings it up to date when it starts", have, s.schema)
	}
	// It has the number of a newer one, or a newer one is about to give it that.
	s.over()
	return ErrOutdated
}

// over says that this program can store nothing more in the database.
func (s *Store) over() { s.outdatedOnce.Do(func() { close(s.outdated) }) }

// termKey is where a context has the term of the leader whose work it is.
type termKey struct{}

// Leading marks what is done under a context as the work of the leader of a term. Its writes go
// through for only as long as no other server has become the leader.
func Leading(ctx context.Context, term int64) context.Context {
	return context.WithValue(ctx, termKey{}, term)
}

// NotLeading is a context for what is stored of the leader's work whoever leads by then: that a message was sent stays
// true when another server has taken over in between.
func NotLeading(ctx context.Context) context.Context { return context.WithValue(ctx, termKey{}, nil) }

// stillLeads refuses a write of the leader's work when this is not the leader any more. It comes
// after the write's turn has begun, and who becomes the leader takes a turn for it, so there is none
// between this and the end of the write.
func (s *Store) stillLeads(ctx context.Context, tx *sql.Tx) error {
	term, ok := ctx.Value(termKey{}).(int64)
	if !ok {
		return nil
	}
	var now int64
	if err := tx.QueryRowContext(ctx, "SELECT term FROM leader WHERE id = 1").Scan(&now); err != nil {
		return err
	}
	if now != term {
		return ErrLost
	}
	return nil
}

// drop ends a connection, with the locks it has, instead of giving it back to the pool.
func drop(conn *sql.Conn) {
	_ = conn.Raw(func(any) error { return driver.ErrBadConn })
	_ = conn.Close()
}

// ErrHeld is for a lock that another program has.
var ErrHeld = errors.New("another dcimsum is at work on this database")

// lock takes a lock of the database's own on a connection, one for each purpose, and waits for it
// for so many seconds. It goes with the connection, and is known to that server of the database only.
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
		if s.galera && strings.Contains(err.Error(), "pxc_strict_mode") {
			// Percona XtraDB Cluster takes no such lock, as it holds on one node only. Every step of a
			// migration passes over what is done already.
			return nil
		}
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
