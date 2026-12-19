//go:build lab

package hw_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/hw"
)

// The two BMCs of the lab that take orders, for machines that exist only in their memory. The
// others of the lab refuse every change.
var (
	rf4   = env("LAB_BMC_RF4", "bmc-rf4")
	ipmi2 = env("LAB_BMC_IPMI2", "bmc-ipmi2")
)

// control signs in to a lab BMC for an order.
func control(t *testing.T, tg collect.BMCTarget, o collect.Order) collect.BMCSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := hw.NewReader(nil).Open(ctx, tg, o)
	if err != nil {
		t.Fatalf("%s: %v", tg.Name, err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	return s
}

// becomes waits until the BMC says what cond looks for.
func becomes(t *testing.T, s collect.BMCSession, what string, cond func(*collect.BMCState) bool) *collect.BMCState {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for {
		st, err := s.State(ctx, true)
		if err != nil {
			t.Fatalf("waiting until %s: %v", what, err)
		}
		if cond(st) {
			return st
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// give sends an order that must be taken.
func give(t *testing.T, s collect.BMCSession, o collect.Order) {
	t.Helper()
	if err := s.Send(context.Background(), o); err != nil {
		t.Fatalf("%+v: %v", o, err)
	}
}

func on(st *collect.BMCState) bool  { return st.Power == collect.PowerOn }
func off(st *collect.BMCState) bool { return st.Power == collect.PowerOff }

// Every order over Redfish, on a machine with a real service in front of it.
func TestLabRedfishOrders(t *testing.T) {
	tg := target("rf4", rf4, "auto", rfUser, rfPass, newPins())
	s := control(t, tg, collect.Order{Action: collect.OrderOn})
	if s.Source() != "redfish" {
		t.Fatalf("over %s", s.Source())
	}
	if st := becomes(t, s, "it is read", func(*collect.BMCState) bool { return true }); st.Power != collect.PowerOn {
		give(t, s, collect.Order{Action: collect.OrderOn})
		becomes(t, s, "it is on", on)
	}
	give(t, s, collect.Order{Action: collect.OrderBoot, Device: collect.BootNetwork})
	becomes(t, s, "it boots from the network once", func(st *collect.BMCState) bool { return st.BootDevice == collect.BootNetwork && !st.BootAlways })
	give(t, s, collect.Order{Action: collect.OrderIdentifyOn})
	becomes(t, s, "the light blinks", func(st *collect.BMCState) bool { return st.Identify == "on" })
	give(t, s, collect.Order{Action: collect.OrderIdentifyOff})
	give(t, s, collect.Order{Action: collect.OrderShutdown})
	becomes(t, s, "it has shut down", off)
	// What it cannot do as it is now is refused, in the BMC's own words.
	if err := s.Send(context.Background(), collect.Order{Action: collect.OrderForceRestart}); collect.ClassOf(err) != collect.Refused {
		t.Errorf("a restart of a machine that is off: %v", err)
	}
	give(t, s, collect.Order{Action: collect.OrderOn})
	st := becomes(t, s, "it is on again", on)
	if st.BootDevice != collect.BootNone {
		t.Errorf("a boot device for once outlived the start: %s", st.BootDevice)
	}
	give(t, s, collect.Order{Action: collect.OrderForceRestart})
	becomes(t, s, "its clock shows the restart", func(now *collect.BMCState) bool { return now.LastReset != st.LastReset })
	s.Close(context.Background())
	if n := sessions(t, rf4, nil); n != 0 {
		t.Errorf("%d sessions left open", n)
	}
}

// The same over IPMI, and what a machine whose operating system does not listen looks like.
func TestLabIPMIOrders(t *testing.T) {
	tg := target("ipmi2", ipmi2, "auto", ipmiUser, ipmiPass, newPins())
	s := control(t, tg, collect.Order{Action: collect.OrderOn})
	if s.Source() != "ipmi" {
		t.Fatalf("over %s", s.Source())
	}
	give(t, s, collect.Order{Action: collect.OrderOn})
	becomes(t, s, "it is on", on)
	for _, o := range []collect.Order{{Action: collect.OrderBoot, Device: collect.BootNetwork}, {Action: collect.OrderBoot, Device: collect.BootDisk, Always: true},
		{Action: collect.OrderBoot, Device: collect.BootNone}} {
		// ipmi_sim takes these and keeps them, but never marks its flags as valid, so they read
		// as no override. Reading them back is tested with another server, in internal/hw/ipmi.
		give(t, s, o)
	}
	give(t, s, collect.Order{Action: collect.OrderIdentifyOn})
	give(t, s, collect.Order{Action: collect.OrderIdentifyOff})
	give(t, s, collect.Order{Action: collect.OrderShutdown})
	time.Sleep(time.Second)
	becomes(t, s, "it is on all the same", on)
	give(t, s, collect.Order{Action: collect.OrderForceRestart})
	give(t, s, collect.Order{Action: collect.OrderForceOff})
	becomes(t, s, "it is off", off)
	give(t, s, collect.Order{Action: collect.OrderOn})
	becomes(t, s, "it is on", on)
}

// BMCs that only let themselves be read say so, and it is not taken for a wrong password.
func TestLabReadOnlyBMCs(t *testing.T) {
	for _, tg := range []collect.BMCTarget{target("rf1", rf1, "redfish", rfUser, rfPass, newPins()), target("ipmi1", ipmi1, "ipmi", ipmiUser, ipmiPass, newPins())} {
		s := control(t, tg, collect.Order{Action: collect.OrderForceOff})
		if st := becomes(t, s, "it is read", func(*collect.BMCState) bool { return true }); st.Power != collect.PowerOn {
			t.Errorf("%s is %s", tg.Name, st.Power)
		}
		err := s.Send(context.Background(), collect.Order{Action: collect.OrderForceOff})
		if c := collect.ClassOf(err); err == nil || c == collect.AuthFailed || errors.Is(err, collect.ErrUnanswered) {
			t.Errorf("%s: %v (class %s)", tg.Name, err, c)
		}
		t.Logf("%s says no with: %v", tg.Name, err)
	}
}

// A BMC that restarts itself is gone for a while and then answers again, with no one signed in.
func TestLabBMCRestart(t *testing.T) {
	r := hw.NewReader(nil)
	tg := target("rf4", rf4, "redfish", rfUser, rfPass, newPins())
	s := control(t, tg, collect.Order{Action: collect.OrderBMCRestart})
	becomes(t, s, "it is read", func(*collect.BMCState) bool { return true })
	give(t, s, collect.Order{Action: collect.OrderBMCRestart})
	answers := func(want bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
			if r.Answers(context.Background(), tg, "redfish") == want {
				return
			}
		}
		t.Fatalf("it never came to answer: %v", want)
	}
	answers(false)
	answers(true)
}
