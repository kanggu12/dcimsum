package collect

import (
	"context"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// A run whose collector does not give up when the run is stopped: Stop still returns after
// stopWait, so that stopping the server does not wait for a device.
func TestStopDoesNotWaitForAStuckRun(t *testing.T) {
	e := newEnv(t)
	e.m.stopWait = 300 * time.Millisecond
	stuck := make(chan struct{})
	defer close(stuck)
	started := make(chan struct{}, 1)
	e.ssh.set(func(context.Context, SSHTarget) (*Result, error) {
		started <- struct{}{}
		// Deaf to the context.
		<-stuck
		return nil, Errorf(Timeout, "stuck")
	})
	c := e.cred("ops", "ssh_password", "ops", "none", vault.Secret{Secret: "pw"})
	dev := e.device("node", func(d *model.DeviceInput) { d.HostIP = ptr("192.0.2.10") })
	e.give(dev, "ssh", c)
	e.m.Start(e.ctx)
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the schedule started no run")
	}
	start := time.Now()
	e.m.Stop()
	if took := time.Since(start); took > 2*time.Second {
		t.Fatalf("Stop took %s", took)
	}
}
