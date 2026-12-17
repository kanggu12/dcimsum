package collect

import (
	"context"
	"testing"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// A panic while a scheduled run collects (a parser meeting output it did not expect) is a
// failed run of that device; the server goes on.
func TestScheduledRunPanic(t *testing.T) {
	e := newEnv(t)
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) { panic("a parser met something new") })
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	r := e.runs(dev)
	if len(r) != 1 || r[0].FinishedAt == nil || *r[0].Outcome != OutcomeFailed || r[0].ErrorClass != Internal {
		t.Fatalf("runs %+v", r)
	}
}

// A panic in a scheduled run outside the collector, where guard does not reach (here the read
// of a setting as the run starts), is caught where the run was launched: the server goes on,
// and the device is free to be collected again.
func TestScheduledRunPanicOutsideTheCollector(t *testing.T) {
	e := newEnv(t)
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	read := e.m.setting
	e.m.setting = func(key string, def int) int {
		// The run's time budget is read only once a run has started, never by the schedule.
		if key == SettingTimeout {
			panic("a setting that cannot be read")
		}
		return read(key, def)
	}
	e.m.schedule(e.ctx)
	e.m.wg.Wait()
	e.m.mu.Lock()
	_, busy := e.m.running[runKey{dev, SourceSSH}]
	e.m.mu.Unlock()
	if busy {
		t.Fatal("the device is still held by the run that stopped")
	}
	if n := len(e.ssh.calls()); n != 0 {
		t.Fatalf("the collector was called %d times", n)
	}
}
