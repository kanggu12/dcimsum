package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// quicker makes the servers' times short.
func quicker(t *testing.T) {
	look, beat, gone := memberLook, memberBeat, memberGone
	memberLook, memberBeat, memberGone = 50*time.Millisecond, 100*time.Millisecond, 1500*time.Millisecond
	t.Cleanup(func() { memberLook, memberBeat, memberGone = look, beat, gone })
}

// several are programs on one database of a server.
func several(t *testing.T, n int) []*Store {
	t.Helper()
	if !storetest.Server() {
		t.Skip("a file has one server")
	}
	where := storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db"))
	var out []*Store
	for range n {
		s, err := Open(context.Background(), where)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		out = append(out, s)
	}
	return out
}

// addSite is a write as any other.
func addSite(ctx context.Context, s *Store, name string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: name})
		return err
	})
}

func join(t *testing.T, s *Store, name string) *Member {
	t.Helper()
	m, err := s.Join(context.Background(), model.Server{Name: name, Address: "http://" + name, Version: "test", Collects: true})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// until waits for something to become so.
func until(t *testing.T, what string, so func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !so(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not within 15 seconds: %s", what)
		}
	}
}

func leads(m *Member) bool { _, ok := m.Term(); return ok }

// All of them store, one of them leads, and another does once that one has left.
func TestOneLeads(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 3)
	a, b, c := join(t, s[0], "a"), join(t, s[1], "b"), join(t, s[2], "c")
	defer c.Leave()
	if !leads(a) || leads(b) || leads(c) {
		t.Fatalf("a %v, b %v, c %v", leads(a), leads(b), leads(c))
	}
	for i, one := range s {
		if err := addSite(ctx, one, fmt.Sprint("Site ", i)); err != nil {
			t.Errorf("server %d: %v", i, err)
		}
	}
	until(t, "each sees the two others", func() bool { return a.Others() == 2 && b.Others() == 2 && c.Others() == 2 })
	list, err := b.Servers(ctx)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v, %v", list, err)
	}
	if v := list[1]; !v.Self || v.Name != "b" || v.Leads || !v.Alive || v.Version != "test" {
		t.Errorf("itself: %+v", v)
	}
	if v := list[0]; v.Self || v.Name != "a" || !v.Leads {
		t.Errorf("the leader: %+v", v)
	}
	a.Leave()
	until(t, "one of the two leads", func() bool { return leads(b) != leads(c) })
	select {
	case <-b.Changed():
	case <-c.Changed():
	case <-time.After(time.Second):
		t.Error("nobody was told")
	}
	b.Leave()
	until(t, "the last one leads", func() bool { return leads(c) })
	if list, _ := c.Servers(ctx); len(list) != 1 {
		t.Errorf("those that left are still there: %+v", list)
	}
}

// One that is gone without a word, in the middle of a write: another leads after its time is over,
// its connection is ended so that the others' writes go on, and what it does as the leader later on
// is refused.
func TestGoneWithoutAWord(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a, b := join(t, s[0], "a"), join(t, s[1], "b")
	defer b.Leave()
	term, _ := a.Term()
	// Its rounds end without its row being taken away, and a write of its stays open.
	a.beatOnce(t)
	a.stop()
	a.done.Wait()
	begun, end := make(chan struct{}), make(chan struct{})
	stuck := make(chan error, 1)
	go func() {
		stuck <- s[0].Write(ctx, func(tx *sql.Tx) error {
			close(begun)
			<-end
			_, err := s[0].CreateSite(ctx, tx, &model.SiteInput{Name: "Half"})
			return err
		})
	}()
	<-begun
	wrote := make(chan error, 1)
	from := time.Now()
	go func() { wrote <- addSite(ctx, s[1], "South") }()
	select {
	case err := <-wrote:
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(from); d < memberGone/2 {
			t.Errorf("the write did not wait for the one before: %v", d)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the write of the other waits for the one that is gone")
	}
	until(t, "the other leads", func() bool { return leads(b) })
	select {
	case <-b.Lost():
	case <-time.After(time.Second):
		t.Error("it was not told that the other is gone")
	}
	close(end)
	if err := <-stuck; err == nil {
		t.Error("the write that was in the middle went through")
	}
	// Back again, it still takes itself for the leader.
	if err := addSite(Leading(ctx, term), s[0], "Late"); !errors.Is(err, ErrLost) || !Gone(err) {
		t.Errorf("what it does as the leader: %v", err)
	}
	// Each of its connections was ended from the other side, and one that nobody has used since says so once.
	until(t, "what anyone may do", func() bool { return addSite(ctx, s[0], "North") == nil })
	now, _ := b.Term()
	if err := addSite(Leading(ctx, now), s[1], "East"); err != nil {
		t.Errorf("the leader: %v", err)
	}
	// The first look may be on a connection that was ended and says so once.
	until(t, "it no longer leads", func() bool { a.round(ctx, true); return !leads(a) })
	var n int
	if err := s[1].r.QueryRowContext(ctx, "SELECT count(*) FROM sites WHERE name IN ('Half', 'Late')").Scan(&n); err != nil || n != 0 {
		t.Errorf("%d, %v", n, err)
	}
}

// beatOnce has the server's row up to date with its connection.
func (m *Member) beatOnce(t *testing.T) {
	t.Helper()
	if !m.beat(context.Background()) {
		t.Fatal("no beat")
	}
}

// The leader stays it through a write that takes longer than its time, its own or another's.
func TestLeadsThroughALongWrite(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a, b := join(t, s[0], "a"), join(t, s[1], "b")
	defer b.Leave()
	defer a.Leave()
	for _, one := range s {
		if err := one.Write(ctx, func(tx *sql.Tx) error {
			// Neither is out of service meanwhile.
			for i, s := range s {
				if from, err := time.Now(), s.Writable(ctx); err != nil || time.Since(from) > memberGone {
					t.Errorf("server %d: %v after %v", i, err, time.Since(from))
				}
			}
			time.Sleep(2 * memberGone)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if !leads(a) || leads(b) {
			t.Fatalf("a %v, b %v", leads(a), leads(b))
		}
	}
	if a.Others() != 1 || b.Others() != 1 {
		t.Errorf("%d, %d", a.Others(), b.Others())
	}
}

// What is checked and then stored holds against another server that does the same at that moment.
func TestTwoWriteAtOnce(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 3)
	const each = 40
	var wg sync.WaitGroup
	for _, one := range s {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range each {
				if err := one.Write(ctx, func(tx *sql.Tx) error {
					var n int
					if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sites").Scan(&n); err != nil {
						return err
					}
					_, err := one.CreateSite(ctx, tx, &model.SiteInput{Name: fmt.Sprintf("Site %03d", n)})
					return err
				}); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Wait()
	var n, last int
	if err := s[0].r.QueryRowContext(ctx, "SELECT count(*), count(DISTINCT name) FROM sites").Scan(&n, &last); err != nil || n != 3*each || last != n {
		t.Errorf("%d sites with %d names, want %d: %v", n, last, 3*each, err)
	}
}

// What one tells reaches the others and not itself, in order and once.
func TestTold(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a, b := join(t, s[0], "a"), join(t, s[1], "b")
	defer b.Leave()
	defer a.Leave()
	from, err := b.LastTold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		if err := a.Tell(ctx, fmt.Sprintf(`["%d é"]`, i)); err != nil {
			t.Fatal(err)
		}
	}
	got, more, err := b.Told(ctx, from, nil)
	if err != nil || more || len(got) != 3 || got[0].Body != `["0 é"]` || got[2].Body != `["2 é"]` {
		t.Fatalf("%+v %v %v", got, more, err)
	}
	if again, _, _ := b.Told(ctx, got[2].ID, nil); len(again) != 0 {
		t.Errorf("again: %+v", again)
	}
	if late, _, _ := b.Told(ctx, got[2].ID, []int64{got[1].ID, got[2].ID + 7}); len(late) != 1 || late[0] != got[1] {
		t.Errorf("one from before: %+v", late)
	}
	if own, _, _ := a.Told(ctx, from, nil); len(own) != 3 || own[0].Body != "" {
		t.Errorf("its own: %+v", own)
	}
}

// A command that is alone keeps the servers out, and is kept out by them.
func TestAlone(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	release, err := s[0].Alone(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s[1].Join(ctx, model.Server{Name: "b"}); !errors.Is(err, ErrHeld) {
		t.Fatalf("a server beside a command: %v", err)
	}
	if _, err := s[1].Alone(ctx); !errors.Is(err, ErrHeld) {
		t.Fatalf("a command beside a command: %v", err)
	}
	// It goes on for longer than a server may be silent.
	time.Sleep(2 * memberGone)
	if _, err := s[1].Join(ctx, model.Server{Name: "b"}); !errors.Is(err, ErrHeld) {
		t.Fatalf("a server beside a long command: %v", err)
	}
	if err := addSite(ctx, s[0], "North"); err != nil {
		t.Fatal(err)
	}
	release()
	b := join(t, s[1], "b")
	defer b.Leave()
	if !leads(b) {
		t.Error("the only server does not lead")
	}
	if list, _ := b.Servers(ctx); len(list) != 1 {
		t.Errorf("%+v", list)
	}
	if _, err := s[0].Alone(ctx); !errors.Is(err, ErrHeld) || !strings.Contains(err.Error(), "b at http://b") {
		t.Fatalf("a command beside a server: %v", err)
	}
	// One that ended without a word is waited for.
	b.stop()
	b.done.Wait()
	if release, err = s[0].Alone(ctx); err != nil {
		t.Fatalf("a command after a server that is gone: %v", err)
	}
	release()
}

// A write waits for its turn for as long as another one's takes, and a server starts meanwhile
// without waiting for it.
func TestWaitsForALongWrite(t *testing.T) {
	quicker(t)
	was := lockWait
	lockWait = time.Second
	t.Cleanup(func() { lockWait = was })
	ctx := context.Background()
	s := several(t, 2)
	began, done := make(chan struct{}), make(chan error, 1)
	go func() {
		done <- s[0].Write(ctx, func(*sql.Tx) error { close(began); time.Sleep(3500 * time.Millisecond); return nil })
	}()
	<-began
	from := time.Now()
	if err := s[1].Migrate(ctx); err != nil || time.Since(from) > time.Second {
		t.Errorf("a start: %v after %v", err, time.Since(from))
	}
	if err := addSite(ctx, s[1], "North"); err != nil || time.Since(from) < 2*time.Second {
		t.Errorf("a write: %v after %v", err, time.Since(from))
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

// One that comes back at another address is one line of the list, and not one that is gone as well.
func TestBackAtAnotherAddress(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a := join(t, s[0], "a")
	a.stop()
	a.done.Wait()
	time.Sleep(memberGone + memberLook)
	again, err := s[1].Join(ctx, model.Server{Name: "a", Address: "http://another", Version: "test", Collects: true})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Leave()
	if list, err := again.Servers(ctx); err != nil || len(list) != 1 || list[0].Address != "http://another" {
		t.Errorf("%+v, %v", list, err)
	}
}

// A newer dcimsum gives the row that writes begin with another name: the older one stores nothing
// more, and is told to end.
func TestOutdated(t *testing.T) {
	ctx := context.Background()
	s := several(t, 2)
	if err := addSite(ctx, s[0], "North"); err != nil {
		t.Fatal(err)
	}
	if _, err := s[1].w.ExecContext(ctx, "UPDATE meta SET value = ? WHERE key = 'schema'", fmt.Sprint(s[1].schema+1)); err != nil {
		t.Fatal(err)
	}
	if _, err := s[1].w.ExecContext(ctx, "DELETE FROM meta WHERE key LIKE 'writes:%'"); err != nil {
		t.Fatal(err)
	}
	if err := addSite(ctx, s[0], "Late"); !errors.Is(err, ErrOutdated) || !Gone(err) {
		t.Fatalf("a write of the older one: %v", err)
	}
	select {
	case <-s[0].Outdated():
	default:
		t.Error("it was not told")
	}
}

// One whose row was taken away, as by a backup that was put back, comes back into the list.
func TestBackInTheList(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 1)
	m := join(t, s[0], "a")
	defer m.Leave()
	if _, err := s[0].side.ExecContext(ctx, "DELETE FROM servers"); err != nil {
		t.Fatal(err)
	}
	until(t, "it is in the list again", func() bool {
		list, err := m.Servers(ctx)
		return err == nil && len(list) == 1 && list[0].Alive && list[0].Leads
	})
}

// A server that is started again after it was killed is the leader at once, as the one it was before
// is known to be gone. Another one waits until that one's time is over.
func TestStartedAgain(t *testing.T) {
	quicker(t)
	// On a busy machine the first one's time may be over before the third has joined, and then the other one leads by
	// right: that says nothing of what is asked here, so it is tried again.
	for range 5 {
		if startedAgain(t) {
			return
		}
	}
	t.Error("the first one's time was over each time before it was started again")
}

func startedAgain(t *testing.T) bool {
	s := several(t, 3)
	a := join(t, s[0], "a")
	term, _ := a.Term()
	a.stop()
	a.done.Wait()
	other := join(t, s[1], "b")
	defer other.Leave()
	if leads(other) {
		return false
	}
	again := join(t, s[2], "a")
	defer again.Leave()
	now, ok := again.Term()
	if !ok && leads(other) {
		return false
	}
	if !ok || now != term+1 {
		t.Errorf("term %d after %d, %v", now, term, ok)
	}
	list, err := again.Servers(context.Background())
	if err != nil || len(list) != 2 {
		t.Errorf("%+v, %v", list, err)
	}
	return true
}

// A server that is to collect nothing leads only where no other is there, and hands over to the first
// that comes.
func TestLeadsLast(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	idle, err := s[0].Join(ctx, model.Server{Name: "a copy to look at", Address: "http://idle", Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Leave()
	if !leads(idle) {
		t.Error("alone it does not lead")
	}
	a := join(t, s[1], "a")
	until(t, "the other leads", func() bool { return leads(a) && !leads(idle) })
	a.Leave()
	until(t, "it leads again", func() bool { return leads(idle) })
}

// After a time in which the database answered nobody, all look gone, and stay what they are.
func TestDatabaseStoodStill(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a, b := join(t, s[0], "a"), join(t, s[1], "b")
	defer b.Leave()
	defer a.Leave()
	until(t, "they see each other", func() bool { return a.Others() == 1 && b.Others() == 1 })
	term, _ := a.Term()
	// As the database does it to them: no round goes through, and then every time is long over.
	for _, m := range []*Member{a, b} {
		m.stop()
		m.done.Wait()
	}
	time.Sleep(memberGone + 2*memberBeat)
	for _, m := range []*Member{b, a} {
		m.life, m.stop = context.WithCancel(ctx)
		m.done.Add(1)
		go m.keep(m.life)
	}
	time.Sleep(2 * memberGone)
	if now, leads := a.Term(); !leads || now != term {
		t.Errorf("the leader of term %d has %d", term, now)
	}
	select {
	case <-b.Lost():
		t.Error("a server that is there was lost")
	default:
	}
}

// The same before the first of it is gone: the list is put right once it is.
func TestBackAtAnotherAddressAtOnce(t *testing.T) {
	quicker(t)
	ctx := context.Background()
	s := several(t, 2)
	a := join(t, s[0], "a")
	a.stop()
	a.done.Wait()
	again, err := s[1].Join(ctx, model.Server{Name: "a", Address: "http://another", Version: "test", Collects: true})
	if err != nil {
		t.Fatal(err)
	}
	defer again.Leave()
	until(t, "it is one line", func() bool { list, err := again.Servers(ctx); return err == nil && len(list) == 1 && list[0].Self })
}

// Two that give one name and one address, each on a machine of its own: the second is taken for the
// first, started again, and both go on, one of them as the leader.
func TestTwins(t *testing.T) {
	quicker(t)
	s := several(t, 2)
	a := join(t, s[0], "a")
	defer a.Leave()
	b := join(t, s[1], "a")
	defer b.Leave()
	until(t, "both are there, and one leads", func() bool {
		list, err := a.Servers(context.Background())
		return err == nil && len(list) == 2 && list[0].Alive && list[1].Alive && leads(a) != leads(b)
	})
}

// The clock that the servers go by is not set forward or back with that of the place the database is in: in the hour that comes
// twice another one took the lead from one that was at work.
func TestClockOfTheDatabase(t *testing.T) {
	s := several(t, 1)[0]
	if s.kind == Postgres {
		t.Skip("its clock is that of no place")
	}
	c, err := s.w.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.ExecContext(t.Context(), "SET time_zone = 'America/New_York'"); err != nil {
		t.Skip("this server knows no places:", err)
	}
	// 2026-11-01, at half past one before and after the clocks are set back.
	for _, at := range []int64{1793511000, 1793514600} {
		var got int64
		if _, err := c.ExecContext(t.Context(), fmt.Sprintf("SET timestamp = %d", at)); err != nil {
			t.Fatal(err)
		}
		if err := c.QueryRowContext(t.Context(), "SELECT "+s.now()).Scan(&got); err != nil || got != at*1000 {
			t.Errorf("at %d it is %d, %v", at*1000, got, err)
		}
	}
	c.ExecContext(t.Context(), "SET timestamp = DEFAULT, time_zone = DEFAULT")
}
