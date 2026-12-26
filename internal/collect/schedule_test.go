package collect

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"sync/atomic"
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
	e.m.apart, e.m.first = time.Millisecond, firstLook(start, time.Minute)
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
	m.apart, m.first = 45*time.Second, firstLook(start, time.Minute)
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
	m.apart = m.tick
	if w := m.wait(k, 5*time.Minute); w != 0 {
		t.Fatalf("the first run waits %s", w)
	}
	seen := map[time.Duration]int{}
	for i := range int64(100) {
		k := runKey{i, SourceSSH}
		m.started[k] = time.Now()
		w := m.wait(k, 5*time.Minute)
		if w < 0 || w >= m.apart || w != m.wait(k, 5*time.Minute) {
			t.Fatalf("device %d waits %s", i, w)
		}
		seen[w/(10*time.Second)]++
		if w := m.wait(k, 0); w != 0 {
			t.Fatalf("one out of turn waits %s", w)
		}
		if w := m.wait(k, m.tick); w >= 45*time.Second {
			t.Fatalf("one due at every look waits %s", w)
		}
		m.took[k] = 20 * time.Second
		if w := m.wait(k, m.tick); w != 0 {
			t.Fatalf("one due at every look that would not be done by the next waits %s", w)
		}
	}
	for part := range time.Duration(6) {
		if n := seen[part]; n < 5 || n > 30 {
			t.Fatalf("%d of a hundred runs start in part %d of the minute's six", n, part)
		}
	}
}

// While a run waits for its time in the minute, one that was read by hand is not read again, and none is once collection
// is off.
func TestWhatWaitsLooksAgain(t *testing.T) {
	for _, off := range []bool{false, true} {
		e := newEnv(t)
		dev := e.sshDevice(nil)
		k := runKey{dev, SourceSSH}
		// Turned off while a run waits, which reads it.
		var stopped atomic.Bool
		e.m.setting = func(key string, def int) int {
			if key == SettingEnabled && stopped.Load() {
				return 0
			}
			return def
		}
		// The first of its turns, at the start of the schedule: long enough to be read by hand meanwhile.
		e.m.tick, e.m.apart = time.Minute, 0
		e.m.launch(e.ctx, dev, SourceSSH, Status, 5*time.Minute, e.m.now())
		e.m.wg.Wait()
		e.m.apart = 2 * time.Second
		for e.m.wait(k, 5*time.Minute) < 300*time.Millisecond {
			e.m.apart += 100 * time.Millisecond
		}
		n := len(e.ssh.calls())
		e.m.launch(e.ctx, dev, SourceSSH, Status, 5*time.Minute, e.m.now())
		if off {
			stopped.Store(true)
		} else {
			time.Sleep(5 * time.Millisecond)
			e.m.collectOne(e.ctx, dev, SourceSSH, Status, nil, true, true)
			n++
		}
		e.m.wg.Wait()
		if got := len(e.ssh.calls()); got != n {
			t.Errorf("collection off %v: %d reads, want %d", off, got, n)
		}
	}
}

// A server that is started again, or takes over, goes on where the one before it was: no more are due than would have been.
func TestTurnsOutliveTheServer(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	const devices, every = 500, 6 * time.Hour
	last := map[int64]time.Time{}
	server := func(from time.Time, looks int) (first int) {
		m := New(nil, nil, nil, nil, nil, nil, nil)
		m.apart, m.first = m.tick, firstLook(from, m.tick)
		for n := range looks {
			now := from.Add(time.Duration(n) * m.tick)
			for i := range int64(devices) {
				k := runKey{i, SourceSSH}
				var at *model.Millis
				if t, ok := last[i]; ok {
					ms := model.Millis(t.UnixMilli())
					at = &ms
				}
				if !m.fullDue(k, OutcomeOK, at, "", every, now) {
					continue
				}
				// Stored as it ends, some time after the look.
				last[i] = now.Add(m.wait(k, every) + 3*time.Second)
				m.startedFull[k], m.started[k] = now, now
				if n == 0 {
					first++
				}
			}
		}
		return first
	}
	if n := server(start, 600); n != devices {
		t.Fatalf("%d read as the first server starts", n)
	}
	at := start.Add(600 * time.Minute)
	for _, second := range []int{0, 7, 25, 44, 59} {
		at = at.Add(time.Duration(second) * time.Second)
		// One in 360 has its turn at any look; some of those of the last ones may be asked again.
		if n := server(at, 200); n > devices/50 {
			t.Errorf("%d of %d are read in full as a server starts at second %d", n, devices, second)
		}
		at = at.Add(200 * time.Minute).Truncate(time.Minute)
	}
}
