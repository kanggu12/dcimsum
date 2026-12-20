package collect

import (
	"context"
	"database/sql"
	"math"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// sshDevice is a device collected over SSH with a credential, for the tests here.
func (e *env) sshDevice(change func(d *model.DeviceInput)) int64 {
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	d := e.device("n", func(d *model.DeviceInput) {
		d.HostIP = ptr("192.0.2.1")
		if change != nil {
			change(d)
		}
	})
	e.give(d, "ssh", c)
	return d
}

// One number that no JSON can hold costs that number, not all that the run read.
func TestANumberThatIsNone(t *testing.T) {
	e := newEnv(t)
	d := e.sshDevice(nil)
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		r := okResult("n")
		r.Facts["processes.top"] = []any{map[string]any{"pid": int64(1), "cpu_percent": math.Inf(1)}}
		return r, nil
	})
	if j := e.collect([]int64{d}, "ssh"); j.State != "done" || j.Failed != 0 {
		t.Fatalf("%+v", j)
	}
	r := e.runs(d)
	if len(r) != 1 || r[0].FinishedAt == nil || *r[0].Outcome != OutcomeOK {
		t.Fatalf("%+v", r)
	}
	if fs, _ := e.s.ListFacts(e.ctx, e.s.Read(), d); len(fs) < 2 {
		t.Fatalf("%d facts stored", len(fs))
	}
}

// What a run read that cannot be stored makes it a failed run, in the job's count too; and a run
// whose end cannot be written at all is closed as soon as it can.
func TestARunThatCannotBeStored(t *testing.T) {
	e := newEnv(t)
	d := e.sshDevice(nil)
	trigger := func(statements ...string) {
		for _, q := range statements {
			e.write(func(tx *sql.Tx) error { _, err := tx.Exec(q); return err })
		}
	}
	kind := string(e.s.Kind())
	trigger(storetest.Refuse(kind, "no_facts", "INSERT", "facts", "1 = 1")...)
	j := e.collect([]int64{d}, "ssh")
	if j.Failed != 1 {
		t.Fatalf("the job counts it as read: %+v", j)
	}
	r := e.runs(d)
	if len(r) != 1 || r[0].FinishedAt == nil || *r[0].Outcome != OutcomeFailed || r[0].ErrorClass != Internal {
		t.Fatalf("%+v", r)
	}
	// Now not even the end can be written.
	trigger(storetest.Refuse(kind, "no_end", "UPDATE", "runs", "1 = 1")...)
	e.collect([]int64{d}, "ssh")
	open := func() (n int) {
		e.s.Read().QueryRow("SELECT count(*) FROM runs WHERE finished_at IS NULL").Scan(&n)
		return n
	}
	if open() != 1 {
		t.Fatalf("%d runs open, the trigger did not hold", open())
	}
	e.m.closeLeft(e.ctx)
	if open() != 1 || len(e.m.left) != 1 {
		t.Fatalf("%d open, %d kept for later", open(), len(e.m.left))
	}
	trigger(storetest.Allow(kind, "no_end", "runs"))
	e.m.closeLeft(e.ctx)
	if open() != 0 || len(e.m.left) != 0 {
		t.Fatalf("%d open, %d kept for later after there was room", open(), len(e.m.left))
	}
}

// An interval past what a duration holds is a week, not every minute.
func TestHugeInterval(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	e.sshDevice(func(d *model.DeviceInput) { d.CollectIntervalMin = ptr(int64(1) << 62) })
	for range 10 {
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
		now = now.Add(time.Hour)
	}
	if n := len(fullOf(e.ssh.calls())); n != 1 {
		t.Fatalf("%d runs in ten hours", n)
	}
}

// A run stored while the clock was ahead does not hold the schedule up once it is right again,
// with the server started anew or not.
func TestClockSetBack(t *testing.T) {
	for _, restart := range []bool{true, false} {
		e := newEnv(t)
		now := time.Now().Add(30 * 24 * time.Hour)
		e.m.now = func() time.Time { return now }
		e.sshDevice(nil)
		tick := func() {
			e.m.schedule(e.ctx)
			e.m.wg.Wait()
		}
		tick()
		e.write(func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE runs SET started_at = ?, finished_at = ?", now.UnixMilli(), now.UnixMilli())
			return err
		})
		if restart {
			e.m.started = map[runKey]time.Time{}
		}
		now = now.Add(-30 * 24 * time.Hour)
		tick()
		if n := len(e.ssh.calls()); n != 2 {
			t.Fatalf("restart %v: %d runs after the clock was set back, want 2", restart, n)
		}
		// Once, and then at its interval again.
		now = now.Add(time.Minute)
		tick()
		if n := len(e.ssh.calls()); n != 2 {
			t.Fatalf("restart %v: %d runs a minute later", restart, n)
		}
	}
}
