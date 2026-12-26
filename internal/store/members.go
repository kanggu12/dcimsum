package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
)

// Several servers of dcimsum work on one database of a server, all of them at once: each answers its
// pages and stores what they send. What only one may do, as collecting from every device, is done by
// the leader. Who that is stands in a row of the database, with the time until which it is, which
// the leader keeps moving on. It is a row and not a lock of the database's: a lock is known to one
// server of the database, and is forgotten when another takes that one's place.
//
// A server that stops hands over at once. One that is gone without a word is followed by another
// when its time is over.

// The times of it. Tests make them shorter.
var (
	// memberLook is how often a server looks who the leader is, and memberBeat how often it says
	// that it is there itself.
	memberLook = time.Second
	memberBeat = 2 * time.Second
	// memberGone is for how long one counts as there after it last said so.
	memberGone = 9 * time.Second
	// memberKept is for how long one that is gone stays in the list.
	memberKept = time.Hour
	// toldKept is for how long what the servers tell each other is kept.
	toldKept = 10 * time.Minute
)

// Member is this program among the servers that work on a database.
type Member struct {
	s  *Store
	me model.Server
	// term is that of this server as the leader, and 0 while it is not.
	term atomic.Int64
	// others is how many others are there, and hearers how many read what is told or did a while ago.
	others, hearers atomic.Int32
	// changed has a word in it when this server became the leader or is not any more, and news when
	// another server was lost, with what it had not told yet.
	changed chan struct{}
	lost    chan struct{}
	// life ends with stop.
	life context.Context
	stop context.CancelFunc
	done sync.WaitGroup
	// looked is when the database last answered a round, and steady when it had done so for long enough
	// after it did not: in between everyone looks gone, as nobody could say that they are there.
	looked, steady atomic.Int64
	// electing is whether it is taking its turn to become the leader.
	electing atomic.Bool
	// ended is how often it was tried to end the connections of one that is gone.
	ended map[string]int
	// twin is whether it was said that another one has its name and address.
	twin bool
	// off is set once it takes the lead no more, and yields while there is one that is to have it
	// before this one.
	off, yields atomic.Bool
}

// now is the clock of the database, in milliseconds.
func (s *Store) now() string {
	if s.kind == Postgres {
		return "CAST(extract(epoch FROM clock_timestamp()) * 1000 AS INTEGER)"
	}
	// Not of now(), which is the local time: in the hour that comes twice as the summer time ends, all servers jumped by an
	// hour, and another one took the lead from one that was at work.
	return "timestampdiff(MICROSECOND, '1970-01-01', utc_timestamp(3)) DIV 1000"
}

// since is a time so long ago.
func (s *Store) since(d time.Duration) string {
	return fmt.Sprintf("%s - %d", s.now(), d.Milliseconds())
}

// Join makes this program one of the servers on the database, which has to be up to date (see
// Migrate). ErrHeld is the answer while a command is at work that no server may work beside.
func (s *Store) Join(ctx context.Context, me model.Server) (*Member, error) {
	return s.join(ctx, me, false)
}

func (s *Store) join(ctx context.Context, me model.Server, alone bool) (*Member, error) {
	me.ID = s.id
	m := &Member{s: s, me: me, changed: make(chan struct{}, 1), lost: make(chan struct{}, 1), ended: map[string]int{}}
	if !alone && me.Address != "" {
		// A write that it was in the middle of, before it ended without a word, would keep the one below
		// waiting.
		var id, session string
		if err := s.side.QueryRowContext(ctx, "SELECT id, session FROM servers WHERE name = ? AND address = ? ORDER BY seen_at DESC LIMIT 1", me.Name, me.Address).Scan(&id, &session); err == nil {
			first, cancel := context.WithTimeout(ctx, memberGone/2)
			s.evict(first, id, session)
			cancel()
		}
	}
	// before are those that were this server, whose connections may still be there.
	var before [][2]string
	err := s.Write(ctx, func(tx *sql.Tx) error {
		// One command that is alone keeps every other out, and is itself kept out by any.
		var there int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM servers WHERE seen_at > "+s.since(memberGone)+" AND (alone = 1 OR ? = 1)", alone).Scan(&there); err != nil {
			return err
		}
		if there > 0 {
			return ErrHeld
		}
		if !alone {
			// One of this name that is gone was this server at another address, as a pod is.
			rows, err := tx.QueryContext(ctx, "SELECT id, session FROM servers WHERE name = ? AND (address = ? AND address <> '' OR seen_at < "+s.since(memberGone)+")", me.Name, me.Address)
			if err != nil {
				return err
			}
			before = nil
			for rows.Next() {
				var id, session string
				if err := rows.Scan(&id, &session); err != nil {
					rows.Close()
					return err
				}
				before = append(before, [2]string{id, session})
			}
			if err := closeRows(rows); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM servers WHERE name = ? AND seen_at < "+s.since(memberGone), me.Name); err != nil {
				return err
			}
		}
		if !alone && me.Address != "" {
			// One of this name at this address was this server before it ended without a word: the
			// address is this one's now. Its time is over at once, and nobody waits for it.
			for _, q := range []string{
				"UPDATE leader SET ends_at = 0 WHERE server IN (SELECT id FROM servers WHERE name = ? AND address = ?)",
				"DELETE FROM servers WHERE name = ? AND address = ?",
			} {
				if _, err := tx.ExecContext(ctx, q, me.Name, me.Address); err != nil {
					return err
				}
			}
		}
		return m.enter(ctx, tx, alone)
	})
	if err != nil {
		return nil, err
	}
	m.life, m.stop = context.WithCancel(context.Background())
	if !alone {
		for _, b := range before {
			m.evictBeside(b[0], b[1])
		}
		m.round(ctx, true)
		if !m.yields.Load() {
			m.elect(ctx)
		}
	}
	m.done.Add(1)
	go m.keep(m.life)
	return m, nil
}

// enter puts this server's row there.
func (m *Member) enter(ctx context.Context, q querier, alone bool) error {
	_, err := q.ExecContext(ctx, "INSERT INTO servers (id, name, address, certificate, version, session, alone, collects, started_at, seen_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, "+m.s.now()+", "+m.s.now()+")",
		m.me.ID, m.me.Name, m.me.Address, m.me.Certificate, m.me.Version, m.s.sessionNow(), alone, m.me.Collects)
	return err
}

// HeldError is an ErrHeld that knows who has the database.
type HeldError struct{ Servers []model.Server }

func (h *HeldError) Error() string {
	var names []string
	for _, s := range h.Servers {
		names = append(names, s.Name+" at "+s.Address)
	}
	return "dcimsum is at work on the database (" + strings.Join(names, ", ") + "); stop it first"
}

func (h *HeldError) Unwrap() error { return ErrHeld }

// Alone takes the database for a command that no server may work beside, until the function it
// returns is called. ErrHeld is the answer while a server is at work. One that ended without a word
// counts as that for some seconds, in which this waits.
func (s *Store) Alone(ctx context.Context) (release func(), err error) {
	seen := map[string]model.Millis{}
	nobody := false
	for {
		release, err = s.takeAlone(ctx)
		if !errors.Is(err, ErrHeld) {
			return release, err
		}
		all, listed := s.Servers(ctx, "")
		if listed != nil {
			// The database of a version that knows of no others.
			return nil, err
		}
		held, silent, there := &HeldError{}, false, false
		for _, v := range all {
			if !v.Alive {
				continue
			}
			held.Servers = append(held.Servers, v)
			if at, known := seen[v.ID]; known && at != v.SeenAt {
				there = true
			} else {
				seen[v.ID], silent = v.SeenAt, true
			}
		}
		if there {
			return nil, held
		}
		if !silent {
			// The last one's time may have run out since it was in the way above. Held once more with nobody there, it is
			// by a version that is in no list.
			if nobody {
				return nil, err
			}
			nobody = true
			continue
		}
		nobody = false
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(memberLook / 2):
		}
	}
}

func (s *Store) takeAlone(ctx context.Context) (release func(), err error) {
	// A server of a version before 0.5.0 says that it is at work with this lock.
	conn, err := s.r.Conn(ctx)
	if err != nil {
		return nil, err
	}
	// With a moment for the last one who had it, as the command before this one: the database gives it
	// free once it sees that the connection is gone.
	if err := s.lock(ctx, conn, "serve", 2); err != nil {
		drop(conn)
		return nil, err
	}
	n, err := s.SchemaVersion(ctx)
	if err != nil || n < s.schema {
		// A database that has no such table yet, or no table at all.
		return func() { drop(conn) }, err
	}
	m, err := s.join(ctx, model.Server{Name: "a command", Version: "command"}, true)
	if err != nil {
		drop(conn)
		return nil, err
	}
	return func() { m.Leave(); drop(conn) }, nil
}

// WaitForOlder waits until no server of a version before 0.5.0 is at work on a database that this
// one is to bring up to date. waits is called when there is one to wait for.
func (s *Store) WaitForOlder(ctx context.Context, waits func()) error {
	n, begun, err := s.serverSchema(ctx, s.r)
	if err != nil || begun && n >= firstShared {
		return err
	}
	conn, err := s.r.Conn(ctx)
	if err != nil {
		return err
	}
	defer drop(conn)
	for said := false; ; {
		err := s.lock(ctx, conn, "serve", 0)
		if !errors.Is(err, ErrHeld) {
			return err
		}
		if !said {
			waits()
			said = true
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(memberLook):
		}
	}
}

// firstShared is the schema from which several servers work at once.
const firstShared = 10

// ID is this server's.
func (m *Member) ID() string { return m.me.ID }

// Term is this server's term as the leader, and false while it is not.
func (m *Member) Term() (int64, bool) {
	t := m.term.Load()
	return t, t > 0
}

// Changed has a word in it each time this server became the leader or is not any more.
func (m *Member) Changed() <-chan struct{} { return m.changed }

// Lost has a word in it when another server is gone, which may have told less than it stored.
func (m *Member) Lost() <-chan struct{} { return m.lost }

// Others is how many other servers are there.
func (m *Member) Others() int { return int(m.others.Load()) }

// Hearers is how many other servers may read what this one tells: also those that have not been heard
// of for a while, which are not taken off the list yet and may go on where they were.
func (m *Member) Hearers() int { return int(m.hearers.Load()) }

// say puts a word into a channel that has room for one.
func say(c chan struct{}) {
	select {
	case c <- struct{}{}:
	default:
	}
}

// lead sets the term and says that it changed.
func (m *Member) lead(term int64) {
	if m.term.Swap(term) != term {
		say(m.changed)
	}
}

// keep goes round until ctx ends.
func (m *Member) keep(ctx context.Context) {
	defer m.done.Done()
	look := time.NewTicker(memberLook)
	defer look.Stop()
	beat := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-look.C:
		}
		due := time.Since(beat) >= memberBeat
		if due {
			beat = time.Now()
		}
		// No longer than the others wait for it.
		one, cancel := context.WithTimeout(ctx, memberGone/2)
		m.round(one, due)
		cancel()
	}
}

// round is one round of keep. A database that does not answer changes nothing: nobody else can
// become the leader in it meanwhile, and one that another answers for says so in the next round.
func (m *Member) round(ctx context.Context, beat bool) {
	if beat && !m.beat(ctx) {
		return
	}
	var server string
	var term int64
	var over, free bool
	var others, hearers, collecting int32
	if err := m.s.side.QueryRowContext(ctx, "SELECT server, term, ends_at < "+m.s.now()+", ends_at = 0, (SELECT count(*) FROM servers WHERE id <> ? AND seen_at > "+m.s.since(memberGone)+"), (SELECT count(*) FROM servers WHERE id <> ? AND seen_at > "+m.s.since(toldKept)+"), (SELECT count(*) FROM servers WHERE id <> ? AND collects = 1 AND seen_at > "+m.s.since(memberGone)+") FROM leader WHERE id = 1", m.me.ID, m.me.ID, m.me.ID).Scan(&server, &term, &over, &free, &others, &hearers, &collecting); err != nil {
		return
	}
	m.settle()
	m.looked.Store(time.Now().UnixNano())
	m.others.Store(others)
	m.hearers.Store(hearers)
	if mine := m.term.Load(); mine > 0 && (server != m.me.ID || term != mine) {
		m.lead(0)
	}
	// One that collects nothing leaves the lead to one that does.
	yields := !m.me.Collects && collecting > 0
	m.yields.Store(yields)
	if mine := m.term.Load(); mine > 0 && yields {
		m.lead(0)
		_, _ = m.s.side.ExecContext(ctx, "UPDATE leader SET ends_at = 0 WHERE id = 1 AND server = ? AND term = ?", m.me.ID, mine)
	}
	if over && (free || m.Steady()) && m.term.Load() == 0 && !m.off.Load() && !yields && m.electing.CompareAndSwap(false, true) {
		// Beside the rounds: its turn may be a long time coming, and the others would take this one
		// for gone.
		m.done.Add(1)
		go func() {
			defer m.done.Done()
			defer m.electing.Store(false)
			wait, cancel := context.WithTimeout(m.life, lockWait)
			defer cancel()
			m.elect(wait)
		}()
	}
}

// settle notes that the database answers, and that this says little yet when it is the first time after a
// while: the others need a moment to say that they are there.
func (m *Member) settle() {
	if m.silent() {
		m.steady.Store(time.Now().Add(memberBeat + 2*memberLook).UnixNano())
	}
}

// silent is whether the database has answered no round for a while.
func (m *Member) silent() bool {
	looked := m.looked.Load()
	return looked > 0 && time.Now().UnixNano()-looked > int64(2*memberBeat)
}

// Steady is whether one that has not been heard of is gone, and not the database just back: which this
// may find out before the first round does.
func (m *Member) Steady() bool { return !m.silent() && time.Now().UnixNano() >= m.steady.Load() }

// beat says that this server is there, and looks which of the others are.
func (m *Member) beat(ctx context.Context) bool {
	res, err := m.s.side.ExecContext(ctx, "UPDATE servers SET seen_at = "+m.s.now()+", session = ? WHERE id = ?", m.s.sessionNow(), m.me.ID)
	if err != nil {
		return false
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		// Gone for so long that it was taken off the list, or a backup was put back.
		if err := m.enter(ctx, m.s.side, false); err != nil {
			return false
		}
	}
	m.settle()
	var writes int
	if err := m.s.side.QueryRowContext(ctx, "SELECT count(*) FROM meta WHERE key = ?", writesRow(m.s.schema)).Scan(&writes); err != nil {
		return false
	} else if writes == 0 {
		m.s.over()
		return false
	}
	if term := m.term.Load(); term > 0 {
		if _, err := m.s.side.ExecContext(ctx, "UPDATE leader SET ends_at = "+m.s.now()+" + ? WHERE id = 1 AND server = ? AND term = ?", memberGone.Milliseconds(), m.me.ID, term); err != nil {
			return false
		}
		// What is told and who is gone is cleaned up by one of them.
		_, _ = m.s.side.ExecContext(ctx, "DELETE FROM events WHERE sent_at < "+m.s.since(toldKept))
		_, _ = m.s.side.ExecContext(ctx, "DELETE FROM servers WHERE seen_at < "+m.s.since(memberKept))
		// One that came back at another address, as a pod does, before the first of it was gone.
		_, _ = m.s.side.ExecContext(ctx, "DELETE FROM servers WHERE seen_at < "+m.s.since(2*memberGone)+" AND name IN (SELECT name FROM (SELECT name FROM servers WHERE seen_at > "+m.s.since(memberGone)+") there)")
	}
	rows, err := m.s.side.QueryContext(ctx, "SELECT id, session, seen_at < "+m.s.since(memberGone)+", name = ? AND address = ? AND address <> '' FROM servers WHERE id <> ?", m.me.Name, m.me.Address, m.me.ID)
	if err != nil {
		return false
	}
	type other struct{ id, session string }
	var gone []other
	for rows.Next() {
		var o other
		var away, twin bool
		if err := rows.Scan(&o.id, &o.session, &away, &twin); err != nil {
			break
		}
		if twin && !away && !m.twin {
			// The second of them was taken for the first, started again, and the first goes on.
			m.twin = true
			slog.Warn("another server on the database has the name and the address of this one, and neither can reach it there: give each of them a --peer-url of its own", "name", m.me.Name, "address", m.me.Address)
		}
		if away {
			gone = append(gone, o)
		} else {
			delete(m.ended, o.id)
		}
	}
	if closeRows(rows) != nil {
		return false
	}
	if !m.Steady() {
		return true
	}
	for _, o := range gone {
		// More than once, for when the database was away as well.
		if m.ended[o.id]++; m.ended[o.id] <= 3 {
			m.evictBeside(o.id, o.session)
		}
		if m.ended[o.id] == 1 {
			say(m.lost)
		}
	}
	return true
}

// elect makes this server the leader when there is none, in a turn of its own: what the one before
// was storing is stored or refused by then.
func (m *Member) elect(ctx context.Context) {
	var term int64
	err := m.s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE leader SET server = ?, term = term + 1, ends_at = "+m.s.now()+" + ? WHERE id = 1 AND ends_at < "+m.s.now(), m.me.ID, memberGone.Milliseconds())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return err
		}
		return tx.QueryRowContext(ctx, "SELECT term FROM leader WHERE id = 1").Scan(&term)
	})
	if err == nil && term > 0 {
		m.lead(term)
	}
}

// Resign hands the lead over: this server takes it no more, and its work as the leader has ended.
func (m *Member) Resign(ctx context.Context) {
	m.off.Store(true)
	if term := m.term.Swap(0); term > 0 {
		_, _ = m.s.side.ExecContext(ctx, "UPDATE leader SET ends_at = 0 WHERE id = 1 AND server = ? AND term = ?", m.me.ID, term)
	}
}

// Leave takes this server off the list.
func (m *Member) Leave() {
	m.stop()
	ctx, cancel := context.WithTimeout(context.Background(), memberGone/2)
	defer cancel()
	m.Resign(ctx)
	m.done.Wait()
	// It may have become the leader in the moment it left.
	_, _ = m.s.side.ExecContext(ctx, "UPDATE leader SET ends_at = 0 WHERE id = 1 AND server = ?", m.me.ID)
	_, _ = m.s.side.ExecContext(ctx, "DELETE FROM servers WHERE id = ?", m.me.ID)
}

// TellDisk notes what room this server has for its data, for the one that leads.
func (m *Member) TellDisk(ctx context.Context, d DiskRoom) error {
	_, err := m.s.side.ExecContext(ctx, "UPDATE servers SET disk_used = ?, disk_free = ?, backup_size = ? WHERE id = ?", d.DiskUsed, d.DiskFree, d.BackupSize, m.me.ID)
	return err
}

// Servers are the servers on the database, by name.
func (m *Member) Servers(ctx context.Context) ([]model.Server, error) {
	return m.s.Servers(ctx, m.me.ID)
}

// Servers are the servers on the database, by name; self is the id of the one that asks, or empty.
func (s *Store) Servers(ctx context.Context, self string) ([]model.Server, error) {
	rows, err := s.side.QueryContext(ctx, "SELECT v.id, v.name, v.address, v.certificate, v.version, v.started_at, v.seen_at, "+s.now()+" - v.seen_at, v.seen_at > "+s.since(memberGone)+
		", l.server IS NOT NULL FROM servers v LEFT JOIN leader l ON l.server = v.id AND l.ends_at > "+s.now()+" WHERE v.alone = 0 ORDER BY v.name, v.started_at, v.id")
	if err != nil {
		return nil, err
	}
	out := []model.Server{}
	for rows.Next() {
		var v model.Server
		var gone int64
		if err := rows.Scan(&v.ID, &v.Name, &v.Address, &v.Certificate, &v.Version, &v.StartedAt, &v.SeenAt, &gone, &v.Alive, &v.Leads); err != nil {
			rows.Close()
			return nil, err
		}
		v.Self, v.Gone = v.ID == self, time.Duration(gone)*time.Millisecond
		out = append(out, v)
	}
	return out, closeRows(rows)
}

// Told is what a server told the others.
type Told struct {
	ID   int64
	Body string
}

// Tell tells the other servers something.
func (m *Member) Tell(ctx context.Context, body string) error {
	_, err := m.s.side.ExecContext(ctx, "INSERT INTO events (server, sent_at, body) VALUES (?, "+m.s.now()+", ?)", m.me.ID, body)
	return err
}

// LastTold is the number of the last thing that was told.
func (m *Member) LastTold(ctx context.Context) (n int64, err error) {
	err = m.s.side.QueryRowContext(ctx, "SELECT coalesce(max(id), 0) FROM events").Scan(&n)
	return n, err
}

// toldMost is how many things are read at once.
const toldMost = 500

// Told is what was told after the thing with a number, and the things with the numbers in also, oldest
// first, and whether there is more. What this server told itself is there without a body.
func (m *Member) Told(ctx context.Context, since int64, also []int64) (out []Told, more bool, err error) {
	where, args := "id > ?", []any{m.me.ID, since}
	if len(also) > 0 {
		where += " OR id IN (?" + strings.Repeat(", ?", len(also)-1) + ")"
		for _, id := range also {
			args = append(args, id)
		}
	}
	rows, err := m.s.side.QueryContext(ctx, "SELECT id, CASE WHEN server = ? THEN '' ELSE body END FROM events WHERE "+where+" ORDER BY id LIMIT ?", append(args, toldMost)...)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var t Told
		if err := rows.Scan(&t.ID, &t.Body); err != nil {
			rows.Close()
			return nil, false, err
		}
		out = append(out, t)
	}
	return out, len(out) == toldMost, closeRows(rows)
}

// noteSession notes how a MySQL knows the connection that writes. On a PostgreSQL the name of the
// connection says whose it is.
func (s *Store) noteSession(ctx context.Context, c driver.Conn) error {
	if s.kind == Postgres {
		return nil
	}
	here, err := askHere(ctx, c)
	if err != nil {
		return err
	}
	number, err := askOne(ctx, c, "SELECT connection_id()")
	if err == nil {
		said := here + "/" + number
		s.session.Store(&said)
	}
	return err
}

// askHere tells which server of MySQL a connection is to, and since when that runs: it numbers its
// connections from the beginning each time it is started.
func askHere(ctx context.Context, c driver.Conn) (string, error) {
	at, err := askOne(ctx, c, "SELECT concat(@@hostname, ':', @@port, '@', timestampdiff(SECOND, '1970-01-01', utc_timestamp()))")
	if err != nil {
		return "", err
	}
	up, err := askOne(ctx, c, "SHOW GLOBAL STATUS LIKE 'Uptime'")
	if err != nil {
		return "", err
	}
	name, now, _ := strings.Cut(at, "@")
	a, _ := strconv.ParseInt(now, 10, 64)
	b, _ := strconv.ParseInt(up, 10, 64)
	return name + "@" + strconv.FormatInt(a-b, 10), nil
}

// sameHere is whether two answers of askHere are of one run of one server: the seconds of the two
// questions in it may be one apart.
func sameHere(a, b string) bool {
	an, as, _ := strings.Cut(a, "@")
	bn, bs, _ := strings.Cut(b, "@")
	x, _ := strconv.ParseInt(as, 10, 64)
	y, _ := strconv.ParseInt(bs, 10, 64)
	return an == bn && x > 0 && x-y <= 2 && y-x <= 2
}

func (s *Store) sessionNow() string {
	if p := s.session.Load(); p != nil {
		return *p
	}
	return ""
}

// evictBeside is evict beside the rounds, as it may have to find another server of the database.
func (m *Member) evictBeside(id, session string) {
	m.done.Go(func() {
		wait, cancel := context.WithTimeout(m.life, memberGone/2)
		defer cancel()
		m.s.evict(wait, id, session)
	})
}

// evict ends the connections of a server that is gone. The database would wait for it, and a write
// that it was in the middle of keeps everyone else's waiting for as long.
func (s *Store) evict(ctx context.Context, id, session string) {
	if s.kind == Postgres {
		// Its own are the only ones that a user may end, and dcimsum's are all of one user.
		_, _ = s.side.ExecContext(ctx, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = current_user AND application_name LIKE ? AND pid <> pg_backend_pid()", "% "+id)
		return
	}
	at, n, ok := strings.Cut(session, "/")
	if !ok || strings.Trim(n, "0123456789") != "" {
		return
	}
	// Each server of the database is asked whether it is the one it was at work on, which alone knows the
	// connection by its number.
	var asked sync.WaitGroup
	for _, one := range s.each {
		asked.Go(func() {
			c, err := one.Connect(ctx)
			if err != nil {
				return
			}
			defer c.Close()
			if here, err := askHere(ctx, c); err == nil && sameHere(here, at) {
				_, _ = c.(driver.ExecerContext).ExecContext(ctx, "KILL "+n, nil)
			}
		})
	}
	asked.Wait()
}
