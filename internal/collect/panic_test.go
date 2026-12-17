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
