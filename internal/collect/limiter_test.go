package collect

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// TestLimiterOrder: in the order they came, a person before all others, and those that do not answer on a quarter of
// the places.
func TestLimiterOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter()
		var mu sync.Mutex
		var order []string
		still, most := 0, 0
		var wg sync.WaitGroup
		wait := func(name string, in lane, d time.Duration) {
			wg.Go(func() {
				release, err := l.acquire(context.Background(), in, func() int { return 8 })
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				order = append(order, name)
				if in == silent {
					still++
					most = max(most, still)
				}
				mu.Unlock()
				time.Sleep(d)
				mu.Lock()
				if in == silent {
					still--
				}
				mu.Unlock()
				release()
			})
			synctest.Wait()
		}
		for i := range 8 {
			wait(fmt.Sprint("first", i), usual, time.Second)
		}
		for i := range 40 {
			wait(fmt.Sprint("dark", i), silent, 10*time.Second)
		}
		for i := range 400 {
			wait(fmt.Sprint("well", i), usual, time.Second)
		}
		wait("person", asked, time.Second)
		began := time.Now()
		wg.Wait()
		// Eight end in one moment, and which of those that go on then writes its name first is chance.
		if i := slices.Index(order, "person"); i < 8 || i >= 16 {
			t.Errorf("a person came %dth", i)
		}
		if most != 2 {
			t.Errorf("%d silent ones at once on 8 places, want 2", most)
		}
		var well []string
		for _, name := range order {
			if name[:4] == "well" {
				well = append(well, name)
			}
		}
		for i, name := range well {
			var n int
			if _, err := fmt.Sscanf(name, "well%d", &n); err != nil || n-i > 8 || i-n > 8 {
				t.Errorf("%s came %dth", name, i)
			}
		}
		// All of the 400 had to wait for at most what the silent ones leave them, six places.
		if i := slices.Index(order, "well399"); i > 440 {
			t.Errorf("the last of the well ones came %dth", i)
		}
		t.Logf("everything took %v", time.Since(began))
	})
}

// TestLimiterGivesUp: one that stops waiting takes no place with it, whenever it stops.
func TestLimiterGivesUp(t *testing.T) {
	l := newLimiter()
	limit := func() int { return 2 }
	var wg sync.WaitGroup
	for i := range 400 {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%7)*100*time.Microsecond)
			defer cancel()
			release, err := l.acquire(ctx, lane(i%3), limit)
			if err != nil {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Error(err)
				}
				return
			}
			time.Sleep(50 * time.Microsecond)
			release()
		})
	}
	wg.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.used != 0 || l.still != 0 || len(l.queue[asked])+len(l.queue[usual])+len(l.queue[silent]) != 0 {
		t.Errorf("left behind: %d places, %d silent, %v", l.used, l.still, l.queue)
	}
}

// TestLimiterCost: twenty thousand that wait took a hundred seconds of processor time when each end of a run woke
// all of them.
func TestLimiterCost(t *testing.T) {
	l := newLimiter()
	spent := func() time.Duration {
		var u syscall.Rusage
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &u); err != nil {
			t.Fatal(err)
		}
		return time.Duration(u.Utime.Nano() + u.Stime.Nano())
	}
	runtime.GC()
	before := spent()
	var wg sync.WaitGroup
	for range 20000 {
		wg.Go(func() {
			release, err := l.acquire(context.Background(), usual, func() int { return 32 })
			if err != nil {
				t.Error(err)
				return
			}
			time.Sleep(100 * time.Microsecond)
			release()
		})
	}
	wg.Wait()
	if d := spent() - before; d > 15*time.Second {
		t.Errorf("20,000 runs took %v of processor time to queue", d)
	} else {
		t.Logf("20,000 runs: %v", d)
	}
}

// TestAPersonDoesNotWaitForTheQueue: a read asked for by a person takes the place of the scheduled one of the same
// device that waits for its turn.
func TestAPersonDoesNotWaitForTheQueue(t *testing.T) {
	e := newEnv(t)
	cred := e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"})
	free := make(chan struct{})
	e.ssh.fn = func(_ context.Context, tg SSHTarget) (*Result, error) {
		if tg.Name == "slow" {
			<-free
		}
		return okResult(tg.Name), nil
	}
	e.set[SettingSSHConcurrency] = 1
	var ids []int64
	for i, name := range []string{"slow", "other", "mine"} {
		id := e.device(name, func(d *model.DeviceInput) { d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", i+10)) })
		e.give(id, "ssh", cred)
		ids = append(ids, id)
	}
	outcome := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	start := func(what string, id int64, manual bool) {
		wg.Go(func() {
			out := e.m.collectOne(e.ctx, id, SourceSSH, Status, nil, manual, true)
			mu.Lock()
			outcome[what] = out
			mu.Unlock()
		})
		time.Sleep(50 * time.Millisecond)
	}
	start("slow", ids[0], false)
	start("other", ids[1], false)
	start("scheduled", ids[2], false)
	start("person", ids[2], true)
	mu.Lock()
	if outcome["scheduled"] != OutcomeSkipped {
		t.Errorf("the scheduled one still waits: %v", outcome)
	}
	mu.Unlock()
	close(free)
	wg.Wait()
	if outcome["person"] != OutcomeOK || outcome["other"] != OutcomeOK {
		t.Errorf("%v", outcome)
	}
	if e.ssh.targets[1].Name != "mine" {
		t.Errorf("%s was read before the one a person asked for", e.ssh.targets[1].Name)
	}
}

// TestSilentOnesAreWaitedForLess: a machine that did not answer gets a short time to answer from the second time on,
// and each fourth time as long as any.
func TestSilentOnesAreWaitedForLess(t *testing.T) {
	e := newEnv(t)
	dev := e.device("n1", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"}))
	answers := false
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		if answers {
			return okResult("n1"), nil
		}
		return nil, Errorf(Unreachable, "no answer in time")
	}
	run := func(manual bool) time.Duration {
		e.m.collectOne(e.ctx, dev, SourceSSH, Status, nil, manual, true)
		return e.ssh.targets[len(e.ssh.targets)-1].Patience
	}
	var got []time.Duration
	for range 6 {
		got = append(got, run(false))
	}
	if want := []time.Duration{0, shortPatience, shortPatience, shortPatience, 0, shortPatience}; !slices.Equal(got, want) {
		t.Errorf("waited %v, want %v", got, want)
	}
	if d := run(true); d != 0 {
		t.Errorf("a person's read waits %v", d)
	}
	answers = true
	run(false)
	if d := run(false); d != 0 {
		t.Errorf("one that answers again: %v", d)
	}
	// A room goes dark: nobody is waited for long, until a minute has passed.
	for i := range int64(outage) {
		e.m.firstSilence(runKey{1000 + i, SourceSSH}, true)
	}
	if d := run(false); d != shortPatience {
		t.Errorf("while a room goes dark: %v", d)
	}
	now := time.Now().Add(2 * time.Minute)
	e.m.now = func() time.Time { return now }
	if d := run(false); d != 0 {
		t.Errorf("two minutes later: %v", d)
	}
}

// TestWattsWhereTheyAreNeeded: a short read asks for them only while the BMC does not say, and nothing scheduled does
// once the firmware could not tell.
func TestWattsWhereTheyAreNeeded(t *testing.T) {
	e := newEnv(t)
	dev := e.device("n1", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"}))
	missing := ""
	e.ssh.fn = func(_ context.Context, tg SSHTarget) (*Result, error) {
		res := okResult("n1")
		res.Partial = tg.Scope == Status
		if missing != "" || tg.NoWatts {
			res.Missing = map[string]string{"system.power_watts": cmp.Or(missing, "unsupported")}
		} else {
			res.Facts["system.power_watts"] = 310.0
		}
		return res, nil
	}
	run := func(scope Scope, manual bool) bool {
		e.m.collectOne(e.ctx, dev, SourceSSH, scope, nil, manual, true)
		return !e.ssh.targets[len(e.ssh.targets)-1].NoWatts
	}
	if run(Status, false) {
		t.Error("a short read asked a machine that never said")
	}
	if !run(Full, false) || !run(Status, false) {
		t.Error("the full read asks, and the short ones once it said")
	}
	// The BMC says it now.
	e.write(func(tx *sql.Tx) error {
		_, err := tx.Exec("UPDATE device_now SET power_from = 'bmc', power_ok = 1, power_seen_at = ? WHERE device_id = ?", model.Now(), dev)
		return err
	})
	if run(Status, false) {
		t.Error("a short read asked although the BMC says it")
	}
	if told, _, err := e.s.Tells(e.ctx, e.s.Read(), dev, "system.power_watts"); err != nil || !told {
		t.Errorf("what was not asked for is gone: %v", err)
	}
	missing = "error"
	run(Full, false)
	if run(Full, false) || run(Status, false) {
		t.Error("asked again after its firmware could not tell")
	}
	if !run(Full, true) {
		t.Error("a person asks for everything")
	}
}

// TestAFullReadThatWasPassedOver: a short read after an order goes before the full one of the same device that waits, which
// is then due as it was and not a day later.
func TestAFullReadThatWasPassedOver(t *testing.T) {
	e := newEnv(t)
	free := make(chan struct{})
	var mu sync.Mutex
	scopes := map[string][]Scope{}
	e.bmc.fn = func(tg BMCTarget, scope Scope) (*Result, error) {
		mu.Lock()
		scopes[tg.Name] = append(scopes[tg.Name], scope)
		mu.Unlock()
		if tg.Name == "slow" {
			<-free
		}
		return &Result{Facts: map[string]any{"bmc.power_state": "on"}}, nil
	}
	e.set[SettingBMCConcurrency] = 1
	cred := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	var ids []int64
	for i, name := range []string{"slow", "mine"} {
		id := e.device(name, func(d *model.DeviceInput) {
			d.BMCAddress, d.BMCProtocol = ptr(fmt.Sprintf("192.0.2.%d", i+10)), "redfish"
		})
		e.give(id, "bmc", cred)
		ids = append(ids, id)
	}
	now := time.Now()
	e.m.now = func() time.Time { return now }
	e.m.launch(e.ctx, ids[0], SourceBMC, Full, 0, now)
	time.Sleep(50 * time.Millisecond)
	e.m.launch(e.ctx, ids[1], SourceBMC, Full, 0, now)
	time.Sleep(50 * time.Millisecond)
	done := make(chan struct{})
	go func() { defer close(done); e.m.collectOne(e.ctx, ids[1], SourceBMC, Status, nil, true, true) }()
	time.Sleep(50 * time.Millisecond)
	close(free)
	<-done
	e.m.wg.Wait()
	if got := scopes["mine"]; len(got) != 1 || got[0] != Status {
		t.Errorf("read %v", got)
	}
	d, err := e.s.GetDevice(e.ctx, e.s.Read(), ids[1])
	if err != nil {
		t.Fatal(err)
	}
	k := runKey{ids[1], SourceBMC}
	if !e.m.fullDue(k, d.Observed.LastBMCFull, d.Observed.LastBMCFullAt, "", DefaultBMCFullInterval*time.Minute, now.Add(time.Minute)) {
		t.Error("the full read is not due a minute later")
	}
}
