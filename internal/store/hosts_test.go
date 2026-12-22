package store

import (
	"context"
	"database/sql/driver"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

// madeHost is one of a database's servers as far as connecting to it goes.
type madeHost struct {
	// state is what it does: "writes", "reads", "away", "silent" or "password".
	state atomic.Pointer[string]
	asked atomic.Int64
	open  atomic.Int64
}

func (h *madeHost) is(state string) { h.state.Store(&state) }

type hostConn struct {
	driver.Conn
	h *madeHost
}

func (c hostConn) Close() error { c.h.open.Add(-1); return nil }

func (h *madeHost) Driver() driver.Driver { return nil }

func (h *madeHost) Connect(ctx context.Context) (driver.Conn, error) {
	h.asked.Add(1)
	switch *h.state.Load() {
	case "away":
		return nil, errors.New("connection refused")
	case "silent":
		<-ctx.Done()
		return nil, ctx.Err()
	case "password":
		return nil, &pgconn.PgError{Code: "28P01", Message: "password authentication failed"}
	}
	h.open.Add(1)
	return hostConn{h: h}, nil
}

func threeHosts(states ...string) (*hosts, []*madeHost) {
	h := &hosts{takes: func(_ context.Context, c driver.Conn) error {
		if *c.(hostConn).h.state.Load() != "writes" {
			return errReadOnly
		}
		return nil
	}}
	var out []*madeHost
	for i, s := range states {
		one := &madeHost{}
		one.is(s)
		out = append(out, one)
		h.each, h.names = append(h.each, one), append(h.names, string(rune('a'+i)))
	}
	return h, out
}

// A connection goes to the server that takes writes, wherever it is in the list, and the next ones go
// there at once.
func TestConnectsToWhoTakesWrites(t *testing.T) {
	for _, first := range []string{"reads", "away", "silent"} {
		h, each := threeHosts(first, "reads", "writes")
		from := time.Now()
		c, err := h.Connect(context.Background())
		if err != nil || c.(hostConn).h != each[2] {
			t.Fatalf("%s: %v %v", first, c, err)
		}
		if d := time.Since(from); d > hostHead+time.Second {
			t.Errorf("%s: after %v", first, d)
		}
		was := each[0].asked.Load()
		if c, err = h.Connect(context.Background()); err != nil || c.(hostConn).h != each[2] || each[0].asked.Load() != was {
			t.Errorf("%s: the second one: %v, the first server was asked again", first, err)
		}
	}
}

// While none takes writes a connection waits for the one that will.
func TestConnectsOnceOneTakesWrites(t *testing.T) {
	h, each := threeHosts("silent", "reads", "reads")
	time.AfterFunc(2*time.Second, func() { each[1].is("writes") })
	from := time.Now()
	c, err := h.Connect(context.Background())
	if err != nil || c.(hostConn).h != each[1] {
		t.Fatalf("%v %v", c, err)
	}
	if d := time.Since(from); d > 3*time.Second {
		t.Errorf("a second and more after it took writes: %v", d)
	}
	// Those that were asked in vain are closed.
	time.Sleep(100 * time.Millisecond)
	if n := each[1].open.Load(); n != 1 {
		t.Errorf("%d connections are open to it", n)
	}
	if n := each[2].open.Load(); n != 0 {
		t.Errorf("%d connections are open to a copy", n)
	}
}

// With none for long enough the answer says why of each, as of a database that does not answer. A
// password that is refused is said at once.
func TestConnectsToNone(t *testing.T) {
	h, _ := threeHosts("away", "reads", "silent")
	_, err := h.Connect(context.Background())
	if !Gone(err) || !strings.Contains(err.Error(), "a: connection refused") || !strings.Contains(err.Error(), "b: it is a copy") || !strings.Contains(err.Error(), "c: ") {
		t.Errorf("%v", err)
	}
	h, _ = threeHosts("password", "password")
	from := time.Now()
	if _, err = h.Connect(context.Background()); err == nil || Gone(err) || !strings.Contains(err.Error(), "password") || time.Since(from) > time.Second {
		t.Errorf("%v after %v", err, time.Since(from))
	}
}

func TestEachHost(t *testing.T) {
	for in, want := range map[string][]string{
		"postgres://u:p@a,b:5433,[::1]:5432/d?sslmode=disable": {"postgres://u:p@a/d?sslmode=disable", "postgres://u:p@b:5433/d?sslmode=disable", "postgres://u:p@[::1]:5432/d?sslmode=disable"},
		"mysql://u:p%2C1@a/d":           {"mysql://u:p%2C1@a/d"},
		"mariadb://a,b/d":               {"mariadb://a/d", "mariadb://b/d"},
		"mysql://u:p@/d?socket=/run/my": {"mysql://u:p@/d?socket=/run/my"},
	} {
		if got := eachHost(in); !slices.Equal(got, want) {
			t.Errorf("%s: %q", in, got)
		}
		if err := CheckAddress(in); err != nil {
			t.Errorf("%s: %v", in, err)
		}
	}
	if got := HostsOf("postgres://u:p@a,b:5433,[::1]:5432/d"); !slices.Equal(got, []string{"a:5432", "b:5433", "[::1]:5432"}) {
		t.Errorf("%q", got)
	}
	if got := HostsOf("mysql://u:p@/d?socket=/run/my"); len(got) != 0 {
		t.Errorf("%q", got)
	}
}
