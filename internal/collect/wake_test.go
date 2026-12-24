package collect

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// bothSides is a device read over SSH and through its BMC.
func bothSides(e *env, n int, ssh, bmc int64) int64 {
	dev := e.device(fmt.Sprintf("n%d", n), func(d *model.DeviceInput) {
		d.HostIP, d.BMCAddress, d.BMCProtocol = ptr(fmt.Sprintf("192.0.2.%d", n+10)), ptr(fmt.Sprintf("198.51.100.%d", n+10)), "redfish"
	})
	e.give(dev, "ssh", ssh)
	e.give(dev, "bmc", bmc)
	return dev
}

// bmcReads counts what a BMC was asked, by scope.
func (e *env) bmcReads() int {
	e.bmc.mu.Lock()
	defer e.bmc.mu.Unlock()
	return len(e.bmc.scopes)
}

// TestTheBMCIsReadWhenTheSystemGoesSilent: at once, once for each time that it does, and for no more devices in a
// minute than the limit when all of them go at the same time.
func TestTheBMCIsReadWhenTheSystemGoesSilent(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	var clock sync.Mutex
	e.m.now = func() time.Time { clock.Lock(); defer clock.Unlock(); return now }
	pass := func(d time.Duration) { clock.Lock(); now = now.Add(d); clock.Unlock() }
	ssh := e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"})
	bmc := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		return nil, Errorf(Unreachable, "the connection failed")
	}
	e.m.base = e.ctx
	one := bothSides(e, 0, ssh, bmc)
	silent := func(id int64) {
		e.m.collectOne(e.ctx, id, SourceSSH, Status, nil, false, true)
		e.m.wg.Wait()
	}
	silent(one)
	if n := e.bmcReads(); n != 1 {
		t.Fatalf("the BMC was read %d times when the system went silent, want once", n)
	}
	pass(5 * time.Minute)
	silent(one)
	if n := e.bmcReads(); n != 1 {
		t.Fatalf("read %d times five minutes later: it is the schedule's turn then", n)
	}
	pass(6 * time.Minute)
	silent(one)
	if n := e.bmcReads(); n != 1 {
		t.Fatalf("read %d times after ten minutes in which it said nothing new, want once", n)
	}
	// It answers again, and goes silent another time.
	was := e.ssh.fn
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) { return okResult("n0"), nil }
	silent(one)
	e.ssh.fn = was
	silent(one)
	if n := e.bmcReads(); n != 2 {
		t.Fatalf("read %d times once it went silent again, want twice", n)
	}
	// A room loses its network.
	pass(time.Hour)
	before := e.bmcReads()
	var ids []int64
	for i := range wakesPerMinute + 15 {
		ids = append(ids, bothSides(e, i+1, ssh, bmc))
	}
	for _, id := range ids {
		silent(id)
	}
	if n := e.bmcReads() - before; n != wakesPerMinute {
		t.Fatalf("%d BMCs were read at once when %d systems went silent, want the limit of %d", n, len(ids), wakesPerMinute)
	}
	// Collection was turned off: nothing is read by itself.
	pass(time.Hour)
	before = e.bmcReads()
	e.setMu.Lock()
	e.set[SettingEnabled] = 0
	e.setMu.Unlock()
	silent(one)
	if n := e.bmcReads() - before; n != 0 {
		t.Fatalf("read %d times with collection turned off", n)
	}
}

// TestASlowDeviceIsReadLessOften: a device takes part in being watched for a tenth of the time at most.
func TestASlowDeviceIsReadLessOften(t *testing.T) {
	if got := spared(3 * time.Second); got >= 5*time.Minute {
		t.Errorf("three seconds: %s", got)
	}
	if got := spared(50 * time.Second); got != 500*time.Second {
		t.Errorf("fifty seconds: %s", got)
	}
	if got := spared(80 * time.Hour); got != maxSpared {
		t.Errorf("without end: %s", got)
	}
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	bmcDevice(e)
	reads := func(minutes int) int {
		before := e.bmcReads()
		for range minutes {
			now = now.Add(time.Minute)
			e.m.schedule(e.ctx)
			e.m.wg.Wait()
		}
		return e.bmcReads() - before
	}
	reads(6)
	quick := reads(60)
	for k := range e.m.took {
		e.m.took[k] = time.Minute
	}
	// One read after the next measures it anew, so it is slowed down before each.
	slow := 0
	for range 60 {
		for k := range e.m.took {
			e.m.took[k] = time.Minute
		}
		slow += reads(1)
	}
	if quick < 11 || slow > 7 {
		t.Errorf("%d reads in an hour of a quick BMC and %d of one that takes a minute, want about 12 and 6", quick, slow)
	}
}

// TestTheProbeIsToldWhatIsKnown: the counters are read twice only where no reading before them is known, a machine
// whose last read did not end is looked over for commands that hang, and its BMC is asked from inside only where
// nobody reads it over the network.
func TestTheProbeIsToldWhatIsKnown(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	dev := e.sshDevice(nil)
	partial := false
	uptime := 1000.0
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		r := okResult("n")
		uptime += 300
		r.Counters = &Counters{Uptime: uptime, CPU: CPUTicks{Total: uptime * 100, Idle: uptime * 75}}
		r.Partial = partial
		return r, nil
	}
	read := func() SSHTarget {
		now = now.Add(5 * time.Minute)
		e.m.collectOne(e.ctx, dev, SourceSSH, Status, nil, false, true)
		c := e.ssh.calls()
		return c[len(c)-1]
	}
	if g := read(); g.Once || !g.Careful || !g.OwnBMC {
		t.Errorf("the first read: once %v, careful %v, own BMC %v", g.Once, g.Careful, g.OwnBMC)
	}
	partial = true
	if g := read(); !g.Once || g.Careful {
		t.Errorf("the second: once %v, careful %v", g.Once, g.Careful)
	}
	// That one waited to its end for what hangs, which the next leaves out: it is not put off for having been long.
	if d := e.m.took[runKey{dev, SourceSSH}]; d != 0 {
		t.Errorf("a read that was cut off counts as %s", d)
	}
	if g := read(); !g.Careful {
		t.Error("after one that did not end the next did not look for what hangs")
	}
	if d := e.m.took[runKey{dev, SourceSSH}]; d == 0 {
		t.Error("a careful read that is slow all the same is not spared")
	}
	now = now.Add(2 * time.Hour)
	if g := read(); g.Once {
		t.Error("after hours without a read the counters are read once")
	}
	var busy float64
	if err := e.s.Read().QueryRow("SELECT cpu_busy FROM device_now WHERE device_id = ?", dev).Scan(&busy); err != nil || busy != 25 {
		t.Errorf("busy %v, %v", busy, err)
	}
}

// TestWakesOfThoseWithoutABMC: machines that have no other side to ask leave what there is of it to the others.
func TestWakesOfThoseWithoutABMC(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	ssh := e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"})
	bmc := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	e.ssh.fn = func(context.Context, SSHTarget) (*Result, error) {
		return nil, Errorf(Unreachable, "the connection failed")
	}
	e.m.base = e.ctx
	for i := range wakesPerMinute {
		dev := e.device(fmt.Sprintf("vm%d", i), func(d *model.DeviceInput) { d.HostIP = ptr(fmt.Sprintf("192.0.2.%d", i+100)) })
		e.give(dev, "ssh", ssh)
		e.m.collectOne(e.ctx, dev, SourceSSH, Status, nil, false, true)
	}
	e.m.wg.Wait()
	one := bothSides(e, 0, ssh, bmc)
	e.m.collectOne(e.ctx, one, SourceSSH, Status, nil, false, true)
	e.m.wg.Wait()
	if n := e.bmcReads(); n != 1 {
		t.Errorf("the BMC of one that stopped was read %d times after %d without one", n, wakesPerMinute)
	}
}

// TestWakesOfThoseLongDead: nor do those say anything new that have not answered for an hour.
func TestWakesOfThoseLongDead(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	ssh := e.cred("ssh", "ssh_password", "root", "none", vault.Secret{Secret: "pw"})
	bmc := e.cred("bmc", "bmc", "admin", "none", vault.Secret{Secret: "pw"})
	dead := map[string]bool{}
	e.ssh.fn = func(_ context.Context, t SSHTarget) (*Result, error) {
		if t.Name == "n200" && !dead[t.Name] {
			return okResult("n200"), nil
		}
		return nil, Errorf(Unreachable, "the connection failed")
	}
	e.m.base = e.ctx
	var old []int64
	for i := range wakesPerMinute {
		old = append(old, bothSides(e, i, ssh, bmc))
	}
	fresh := bothSides(e, 200, ssh, bmc)
	round := func(ids ...int64) {
		for _, id := range ids {
			e.m.collectOne(e.ctx, id, SourceSSH, Status, nil, false, true)
		}
		e.m.wg.Wait()
	}
	round(append(old, fresh)...)
	for range 5 {
		now = now.Add(11 * time.Minute)
		round(append(old, fresh)...)
	}
	// And now n200 stops.
	now = now.Add(11 * time.Minute)
	round(old...)
	before := e.bmcReads()
	dead["n200"] = true
	round(fresh)
	if n := e.bmcReads() - before; n != 1 {
		t.Errorf("the BMC of one that just stopped was read %d times after %d dead ones", n, wakesPerMinute)
	}
}
