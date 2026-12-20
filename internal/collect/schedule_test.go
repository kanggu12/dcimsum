package collect

import (
	"database/sql"
	"testing"
	"time"
)

// A device read every five minutes is read every five, however long a read takes and though the
// schedule is looked at once a minute, at moments that are never a minute apart to the second.
func TestIntervalIsCountedFromTheStart(t *testing.T) {
	e := newEnv(t)
	e.m.tick = time.Minute
	start := time.Now()
	now := start
	e.m.now = func() time.Time { return now }
	e.sshDevice(nil)
	for i := range 61 {
		now = start.Add(time.Duration(i)*time.Minute + time.Duration(i%3)*time.Second)
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
		// Each read ends a little after it was started.
		e.write(func(tx *sql.Tx) error {
			_, err := tx.Exec("UPDATE runs SET finished_at = ? WHERE id = (SELECT id FROM (SELECT max(id) AS id FROM runs) newest) AND finished_at < ?", now.UnixMilli()+20000, now.UnixMilli())
			return err
		})
	}
	if n := len(e.ssh.calls()); n != 13 {
		t.Fatalf("%d reads in an hour of one every five minutes, want 13", n)
	}
}

// What the BMC says of the whole machine changed: its parts are read then, not a day later.
func TestFullReadWhenHealthChanges(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	bmcDevice(e)
	health := "critical"
	e.bmc.mu.Lock()
	e.bmc.fn = func(_ BMCTarget, scope Scope) (*Result, error) {
		return &Result{Facts: map[string]any{"bmc.power_state": "on", "bmc.health": health}, Missing: map[string]string{}}, nil
	}
	e.bmc.mu.Unlock()
	full := func() (n int) {
		e.bmc.mu.Lock()
		defer e.bmc.mu.Unlock()
		for _, s := range e.bmc.scopes {
			if s == Full {
				n++
			}
		}
		return n
	}
	pass := func(hours int) {
		for range hours * 12 {
			now = now.Add(5*time.Minute + time.Second)
			e.m.schedule(e.ctx)
			e.m.wg.Wait()
		}
	}
	pass(1)
	if n := full(); n != 1 {
		t.Fatalf("%d full reads while nothing changed", n)
	}
	e.bmc.mu.Lock()
	health = "ok"
	e.bmc.mu.Unlock()
	pass(1)
	if n := full(); n != 2 {
		t.Fatalf("%d full reads after the power supply was replaced, want one more", n)
	}
	pass(3)
	if n := full(); n != 2 {
		t.Fatalf("%d full reads hours later", n)
	}
}
