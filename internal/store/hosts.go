package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
)

// A database that is kept on several servers has one address with all of them in it. One of them
// takes writes at a time, or each does (Galera), and which that is changes when one is gone. A
// connection goes to one that takes writes, reads too: a copy may be behind, and a page would not
// show what its reader has just stored.

// hosts connects to the one of several servers that takes writes.
type hosts struct {
	each  []driver.Connector
	names []string
	// takes is whether the server of a connection takes writes, an error saying why not.
	takes func(ctx context.Context, c driver.Conn) error

	mu sync.Mutex
	// last is the one that the last connection went to, which is asked first: the connections of a
	// pool are then all to the same.
	last int
}

func (h *hosts) Driver() driver.Driver { return h.each[0].Driver() }

const (
	// hostHead is how long the one that was good last has to itself before the others are asked too.
	hostHead = time.Second
	// hostWait is how long they have for one of them to take writes. While the database chooses the
	// next one none does, and it is chosen in some seconds: whoever waits for a connection gets it
	// then, and need not ask again.
	hostWait = 6 * time.Second
	// hostAgain is how long after its answer one is asked again.
	hostAgain = 250 * time.Millisecond
)

// Connect opens a connection to the first that takes writes. One that is gone without a word does not
// say so, and the others are asked beside it.
func (h *hosts) Connect(ctx context.Context) (driver.Conn, error) {
	h.mu.Lock()
	first := h.last
	h.mu.Unlock()
	type answer struct {
		i   int
		c   driver.Conn
		err error
	}
	ctx, stop := context.WithTimeout(ctx, hostWait)
	defer stop()
	answers := make(chan answer, len(h.each))
	// no has a word in it once the first one has said that it takes none.
	no := make(chan struct{}, 1)
	ask := func(i int) {
		var why error
		for {
			c, err := h.one(ctx, i)
			if err == nil {
				answers <- answer{i, c, nil}
				return
			}
			if why == nil || ctx.Err() == nil {
				// What it said itself, and not that the time was over.
				why = err
			}
			say(no)
			if !lasting(err) {
				select {
				case <-ctx.Done():
				case <-time.After(hostAgain):
					continue
				}
			}
			answers <- answer{i, nil, why}
			return
		}
	}
	go ask(first)
	asked, answered := 1, 0
	head := time.NewTimer(hostHead)
	defer head.Stop()
	others := func() {
		for i := range h.each {
			if i != first && asked < len(h.each) {
				asked++
				go ask(i)
			}
		}
	}
	why := make([]error, len(h.each))
	for {
		select {
		case <-head.C:
			others()
		case <-no:
			others()
		case a := <-answers:
			answered++
			if a.err != nil {
				why[a.i] = a.err
				if answered < len(h.each) {
					continue
				}
				if !slices.ContainsFunc(why, func(err error) bool { return !lasting(err) }) {
					// All of them refuse who signs in, which no waiting changes.
					return nil, h.none(why)
				}
				return nil, &unreachable{h.none(why)}
			}
			h.mu.Lock()
			h.last = a.i
			h.mu.Unlock()
			// Whoever else connects meanwhile is let go.
			go func(left int) {
				for range left {
					if o := <-answers; o.c != nil {
						o.c.Close()
					}
				}
			}(asked - answered)
			return a.c, nil
		}
	}
}

// one connects to one server, when that takes writes.
func (h *hosts) one(ctx context.Context, i int) (driver.Conn, error) {
	c, err := h.each[i].Connect(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.takes(ctx, c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// lasting is whether a server refuses what it is asked with, and not that it takes writes just now:
// the name or the password, or a database that it does not have.
func lasting(err error) bool {
	var pe *pgconn.PgError
	var me *mysql.MySQLError
	switch {
	case errors.As(err, &pe):
		return strings.HasPrefix(pe.Code, "28") || pe.Code == "3D000" || pe.Code == "42501"
	case errors.As(err, &me):
		return me.Number == 1044 || me.Number == 1045 || me.Number == 1049
	}
	return false
}

// none says of each why it was not taken.
func (h *hosts) none(why []error) error {
	var says []string
	for i, err := range why {
		says = append(says, h.names[i]+": "+plainConnect(err).Error())
	}
	return fmt.Errorf("none of the database's servers takes writes (%s)", strings.Join(says, "; "))
}

// Why a server of the database is not taken.
var (
	errReadOnly = errors.New("it is a copy that is only read")
	errCutOff   = errors.New("it is cut off from the others that keep the database")
)

// takesWrites asks a server of a database whether it takes writes.
func takesWrites(kind Kind) func(ctx context.Context, c driver.Conn) error {
	if kind == Postgres {
		return func(ctx context.Context, c driver.Conn) error {
			// On in a copy too, whatever is set.
			said, err := askOne(ctx, c, "SELECT current_setting('transaction_read_only')")
			if err == nil && said != "off" {
				err = errReadOnly
			}
			return err
		}
	}
	return func(ctx context.Context, c driver.Conn) error {
		said, err := askOne(ctx, c, "SELECT @@global.read_only")
		if err != nil {
			return err
		}
		if said != "0" {
			return errReadOnly
		}
		// A node of a Galera cluster that has lost most of the others answers all the same, and says
		// of every table that it is not ready. One that is in no cluster has no such variable, or has
		// it off. Percona's shows it as the connection's own.
		if said, err = askOne(ctx, c, "SHOW VARIABLES LIKE 'wsrep_on'"); err != nil {
			return err
		}
		if strings.EqualFold(said, "ON") {
			if said, err = askOne(ctx, c, "SHOW GLOBAL STATUS LIKE 'wsrep_ready'"); err != nil {
				return err
			}
			if !strings.EqualFold(said, "ON") {
				return errCutOff
			}
		}
		// The same in MySQL's group replication, where a write waits for the others for ever. Who may
		// not read this table is not told, and a MariaDB has none.
		if said, err = askOne(ctx, c, "SELECT count(*) > 0 AND 2 * sum(member_state = 'UNREACHABLE') >= count(*) FROM performance_schema.replication_group_members"); err == nil && said == "1" {
			return errCutOff
		}
		return ctx.Err()
	}
}

// askOne is the first value of the first row that a query gives, as text.
func askOne(ctx context.Context, c driver.Conn, query string) (string, error) {
	rows, err := c.(driver.QueryerContext).QueryContext(ctx, query, nil)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	row := make([]driver.Value, len(rows.Columns()))
	if err := rows.Next(row); err != nil {
		if errors.Is(err, io.EOF) {
			return "", nil
		}
		return "", err
	}
	if b, ok := row[len(row)-1].([]byte); ok {
		return string(b), nil
	}
	return fmt.Sprint(row[len(row)-1]), nil
}
