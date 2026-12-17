package collect

import (
	"testing"
	"time"
)

// A full read that fails (the BMC was away for a moment) is tried again soon, not a day later:
// a new device would show no inventory for a day.
func TestFailedFullReadIsTriedAgainSoon(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.m.now = func() time.Time { return now }
	bmcDevice(e)
	fail := true
	e.bmc.mu.Lock()
	e.bmc.fn = func(_ BMCTarget, scope BMCScope) (*Result, error) {
		if fail {
			return nil, Errorf(Unreachable, "away for a moment")
		}
		return &Result{Facts: map[string]any{"bmc.power_state": "on"}, Missing: map[string]string{}}, nil
	}
	e.bmc.mu.Unlock()
	tick := func() {
		e.m.schedule(e.ctx)
		e.m.wg.Wait()
	}
	tick()
	e.bmc.mu.Lock()
	fail = false
	e.bmc.mu.Unlock()
	scopes := func() []BMCScope {
		e.bmc.mu.Lock()
		defer e.bmc.mu.Unlock()
		return append([]BMCScope(nil), e.bmc.scopes...)
	}
	// Status reads every five minutes meanwhile; within the hour a full read again.
	for range 12 {
		now = now.Add(5*time.Minute + time.Second)
		tick()
	}
	s := scopes()
	full := 0
	for _, sc := range s {
		if sc == Full {
			full++
		}
	}
	if s[0] != Full || full < 2 {
		t.Fatalf("scopes in the first hour after a failed full read: %v", s)
	}
	// After a full read that worked, the next is a day away.
	n := len(s)
	for range 12 {
		now = now.Add(5*time.Minute + time.Second)
		tick()
	}
	for _, sc := range scopes()[n:] {
		if sc == Full {
			t.Fatalf("a full read within the hour after one that worked: %v", scopes())
		}
	}
}
