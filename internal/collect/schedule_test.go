package collect

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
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

// A machine that was started from here is asked at each look until it answers, and then as often as any other.
func TestAStartingMachineIsAskedSooner(t *testing.T) {
	e := newEnv(t)
	e.m.tick = time.Minute
	now := time.Now()
	e.m.now = func() time.Time { return now }
	dev := e.sshDevice(nil)
	up := false
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		if !up {
			return nil, Errorf(Unreachable, "the connection failed")
		}
		return okResult("n"), nil
	}
	reads := func(minutes int) int {
		before := len(e.ssh.calls())
		for range minutes {
			now = now.Add(time.Minute)
			e.m.schedule(e.ctx)
			e.m.wg.Wait()
		}
		return len(e.ssh.calls()) - before
	}
	reads(1)
	if n := reads(10); n != 2 {
		t.Fatalf("%d reads in ten minutes of a machine that does not answer, want 2", n)
	}
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO power_actions (device_id, action, state, created_at, sent_at, finished_at) VALUES (?, 'on', 'confirmed', ?, ?, ?)", dev, model.Now(), model.Now(), model.Now())
		return err
	})
	if n := reads(4); n != 4 {
		t.Fatalf("%d reads in the four minutes after it was turned on, want one a minute", n)
	}
	up = true
	reads(1)
	if n := reads(10); n != 2 {
		t.Fatalf("%d reads in the ten minutes after it answered, want 2", n)
	}
}

// All are read as the server starts. From then on each has its own turn in the round, and none waits longer than that; so
// it stays after the full reads, which have turns as well.
func TestReadsAreSpreadOverTheRound(t *testing.T) {
	e := newEnv(t)
	e.m.tick = time.Minute
	start := time.Now()
	now := start
	e.m.now = func() time.Time { return now }
	// What Start has, but short enough to be waited for here.
	e.m.apart, e.m.first = time.Millisecond, start
	e.m.setting = func(key string, def int) int {
		if key == SettingSSHInterval {
			return 60
		}
		return def
	}
	const devices, minutes = 50, 200
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	at := map[string][]int{}
	full := make([]int, minutes)
	var mu sync.Mutex
	minute := 0
	e.ssh.set(func(_ context.Context, to SSHTarget) (*Result, error) {
		mu.Lock()
		defer mu.Unlock()
		at[to.Name] = append(at[to.Name], minute)
		if to.Scope == Full {
			full[minute]++
		}
		return &Result{Facts: map[string]any{}, Missing: map[string]string{}}, nil
	})
	for i := range devices {
		dev := e.device(fmt.Sprintf("node%d", i), func(d *model.DeviceInput) { d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", i+1)) })
		e.give(dev, "ssh", c)
	}
	for ; minute < minutes; minute++ {
		// No look comes to the moment.
		now = start.Add(time.Duration(minute)*time.Minute + time.Duration(minute%3-1)*20*time.Millisecond)
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
	}
	per := make([]int, minutes)
	for name, all := range at {
		for i, m := range all {
			per[m]++
			if i > 0 && m-all[i-1] > 5 {
				t.Errorf("%s was read in the minutes %v", name, all)
				break
			}
		}
	}
	if len(at) != devices || per[0] != devices || full[0] != devices {
		t.Fatalf("%d devices read, %d of them at once and %d in full", len(at), per[0], full[0])
	}
	// Ten a minute if they were spread to the second, and one in full.
	for m := 6; m < minutes; m++ {
		if n := per[m]; n < 3 || n > 22 || full[m] > 6 {
			t.Fatalf("%d of %d were read in minute %d, %d in full: %v", n, devices, m, full[m], per)
		}
	}
	sum := 0
	for _, n := range full[60:] {
		sum += n
	}
	if want := devices * (minutes - 60) / 60; sum < want*9/10 || sum > want*12/10 {
		t.Fatalf("%d full reads in %d minutes, want about %d", sum, minutes-60, want)
	}
}

// Whatever was read together out of turn, as many machines that were turned on at once, is not from then on.
func TestReadTogetherFindTheirTurns(t *testing.T) {
	m := New(nil, nil, nil, nil, nil, nil, nil)
	start := time.Now()
	m.apart, m.first = 45*time.Second, start
	const devices = 200
	last := start.Add(17 * time.Minute)
	for i := range int64(devices) {
		m.started[runKey{i, SourceBMC}] = last
	}
	var per [5]int
	for look := range 5 {
		now := last.Add(time.Duration(look+1) * time.Minute)
		for i := range int64(devices) {
			k := runKey{i, SourceBMC}
			if m.started[k] == last && m.due(k, nil, 5*time.Minute, now) {
				m.started[k] = now
				per[look]++
			}
		}
	}
	for _, n := range per {
		if n < devices/10 || n > devices*3/10 {
			t.Fatalf("read in the five minutes after: %v", per)
		}
	}
	// One that is slow to answer is not asked sooner for it.
	k := runKey{devices, SourceBMC}
	m.started[k], m.took[k] = last, time.Minute
	for look := range 9 {
		if m.due(k, nil, 5*time.Minute, last.Add(time.Duration(look+1)*time.Minute)) {
			t.Fatalf("a device that needs a minute to answer is due after %d", look+1)
		}
	}
}

// Those that are due at one look start one after the other, each always as long after it.
func TestRunsOfOneLookStartApart(t *testing.T) {
	m := New(nil, nil, nil, nil, nil, nil, nil)
	k := runKey{1, SourceSSH}
	if w := m.wait(k, 5*time.Minute); w != 0 {
		t.Fatalf("without a schedule it waits %s", w)
	}
	m.apart = 45 * time.Second
	if w := m.wait(k, 5*time.Minute); w != 0 {
		t.Fatalf("the first run waits %s", w)
	}
	seen := map[time.Duration]bool{}
	for i := range int64(100) {
		k := runKey{i, SourceSSH}
		m.started[k] = time.Now()
		w := m.wait(k, 5*time.Minute)
		if w < 0 || w >= m.apart || w != m.wait(k, 5*time.Minute) {
			t.Fatalf("device %d waits %s", i, w)
		}
		seen[w/(5*time.Second)] = true
		if w := m.wait(k, 0); w != 0 {
			t.Fatalf("one out of turn waits %s", w)
		}
		m.took[k] = 20 * time.Second
		if w := m.wait(k, m.tick); w != 0 {
			t.Fatalf("one due at every look that would not be done by the next waits %s", w)
		}
	}
	if len(seen) != 9 {
		t.Fatalf("a hundred runs start in %d of the nine parts of the time", len(seen))
	}
}
