package snmp

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/snmp/agent"
)

// The PDUs of these tests are those of the agent (internal/snmp/agent/devices.go), whose objects and
// numbers are PowerNet-MIB 4.5.8's and PDU2-MIB 202410070000Z's; switched as set.go does it.

// fast are the waits of switching in a test: the PDU's second is 10 ms.
var fast = OutletTimes{Look: 10 * time.Millisecond, Settle: 400 * time.Millisecond, Second: 10 * time.Millisecond}

// writable is a PDU that reads to "public" and writes to "private", whose outlets take 20 ms to
// switch, and the targets to write and to read it.
func writable(t *testing.T, v *agent.Values, sw *agent.Switched, fault func(int, string, int) agent.Fault) (write, read collect.SNMPTarget) {
	t.Helper()
	read = serve(t, &agent.Agent{Values: v, Community: "public", WriteCommunity: "private", Set: sw.Set, Fault: fault})
	read.Kind = "pdu"
	write = read
	write.Community = "private"
	return write, read
}

func switchOutlets(t *testing.T, write, read collect.SNMPTarget, order string, outlets ...string) ([]OutletResult, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	return SwitchOutlets(ctx, write, read, outlets, order, fast)
}

// state is what the PDU says of an outlet now, from its own list.
func state(t *testing.T, v *agent.Values, oid string) int64 {
	t.Helper()
	n, ok := v.Number(oid)
	if !ok {
		t.Fatalf("no %s", oid)
	}
	return n
}

func TestSwitchOutletsAPC(t *testing.T) {
	v := agent.APC("pdu-a", "ZA1234567890", 1840, 27)
	// Outlet 4 stays off for two of the PDU's seconds in a cycle.
	v.Int("1.3.6.1.4.1.318.1.1.26.9.2.1.1.7.4", 2)
	sw := &agent.Switched{Second: 10 * time.Millisecond, Lag: 20 * time.Millisecond}
	write, read := writable(t, v, sw, nil)
	apcState := func(o string) int64 { return state(t, v, "1.3.6.1.4.1.318.1.1.26.9.2.3.1.5."+o) }

	got, err := switchOutlets(t, write, read, OutletOff, "1", "Outlet 02", "outlet 99")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got[:2] {
		if r.Err != nil || !r.Sent || r.Before != OutletOn || r.After != OutletOff {
			t.Errorf("%+v", r)
		}
	}
	if r := got[2]; r.Err == nil || r.Err.Class != collect.NotConfigured || r.Sent {
		t.Errorf("an outlet the PDU does not have: %+v", r)
	}
	if apcState("1") != 1 || apcState("2") != 1 || apcState("3") != 2 {
		t.Errorf("states %d %d %d", apcState("1"), apcState("2"), apcState("3"))
	}
	// On an outlet that is on already, nothing is sent.
	before := sw.Taken()
	got, err = switchOutlets(t, write, read, OutletOn, "3", "8")
	if err != nil || got[0].Sent || got[0].Err != nil || got[0].After != OutletOn || !got[1].Sent || got[1].Err != nil || got[1].After != OutletOn {
		t.Errorf("%+v %v", got, err)
	}
	if sw.Taken() != before+1 {
		t.Errorf("%d orders for one", sw.Taken()-before)
	}
	// A cycle is seen off and then on, after the outlet's own wait.
	start := time.Now()
	got, err = switchOutlets(t, write, read, OutletCycle, "4")
	if err != nil || got[0].Err != nil || got[0].Before != OutletOn || got[0].After != OutletOn || got[0].Wait != 20*time.Millisecond {
		t.Errorf("cycle: %+v %v", got, err)
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Errorf("the cycle was over in %s", time.Since(start))
	}
}

func TestSwitchOutletsOtherMakers(t *testing.T) {
	sw := &agent.Switched{Second: 10 * time.Millisecond}
	v := agent.OldAPC("pdu-b", "ZA0987654321")
	write, read := writable(t, v, sw, nil)
	got, err := switchOutlets(t, write, read, OutletOn, "2")
	if err != nil || got[0].Err != nil || got[0].Before != OutletOff || got[0].After != OutletOn {
		t.Errorf("old APC: %+v %v", got, err)
	}
	if n := state(t, v, "1.3.6.1.4.1.318.1.1.12.3.5.1.1.4.2"); n != 1 {
		t.Errorf("old APC outlet 2 is %d", n)
	}
	v = agent.Raritan("pdu-c", "PX3000001")
	write, read = writable(t, v, sw, nil)
	got, err = switchOutlets(t, write, read, OutletOff, "3")
	if err != nil || got[0].Err != nil || got[0].Before != OutletOn || got[0].After != OutletOff {
		t.Errorf("Raritan: %+v %v", got, err)
	}
	if n := state(t, v, "1.3.6.1.4.1.13742.6.4.1.2.1.3.1.3"); n != 8 {
		t.Errorf("Raritan outlet 3 is %d", n)
	}
	got, err = switchOutlets(t, write, read, OutletCycle, "4")
	if err != nil || got[0].Err != nil || got[0].Before != OutletOff || got[0].After != OutletOn {
		t.Errorf("Raritan cycle of an outlet that was off: %+v %v", got, err)
	}
	// One that the standard lists alone know switches nothing.
	write, read = writable(t, agent.PlainPDU("pdu-d"), sw, nil)
	if _, err := switchOutlets(t, write, read, OutletOff, "1"); collect.ClassOf(err) != collect.Unsupported {
		t.Errorf("plain PDU: %v", err)
	}
}

// A PDU made ready has its outlets read and nothing set: an outlet it does not have is named then,
// and one that is let go is sent nothing. A wrong credential and a PDU that switches nothing are
// found then too.
func TestPrepareOutlets(t *testing.T) {
	v := agent.APC("pdu-a", "ZA1234567890", 1840, 27)
	sw := &agent.Switched{Second: 10 * time.Millisecond}
	write, read := writable(t, v, sw, nil)
	p, err := PrepareOutlets(t.Context(), write, read, []string{"Outlet 1", "99"}, OutletOff, fast)
	if err != nil {
		t.Fatal(err)
	}
	got := p.Outlets()
	if got[0].Err != nil || got[0].Before != OutletOn || got[0].Sent {
		t.Errorf("outlet 1: %+v", got[0])
	}
	if got[1].Err == nil || got[1].Err.Class != collect.NotConfigured {
		t.Errorf("outlet 99: %+v", got[1])
	}
	p.Close()
	if sw.Taken() != 0 || state(t, v, "1.3.6.1.4.1.318.1.1.26.9.2.3.1.5.1") != 2 {
		t.Errorf("%d orders taken; outlet 1 is %d", sw.Taken(), state(t, v, "1.3.6.1.4.1.318.1.1.26.9.2.3.1.5.1"))
	}
	bad := write
	bad.Community = "guessed"
	if _, err := PrepareOutlets(t.Context(), bad, read, []string{"1"}, OutletOff, fast); collect.ClassOf(err) != collect.AuthFailed {
		t.Errorf("a wrong community: %v", err)
	}
	write, read = writable(t, agent.PlainPDU("pdu-d"), sw, nil)
	if _, err := PrepareOutlets(t.Context(), write, read, []string{"1"}, OutletOff, fast); collect.ClassOf(err) != collect.Unsupported {
		t.Errorf("a PDU that switches nothing: %v", err)
	}
}

// What goes wrong, with what the PDU then says of its outlets: nothing switched that was not meant to.
func TestSwitchOutletsFailures(t *testing.T) {
	apcState := func(v *agent.Values, o string) int64 { return state(t, v, "1.3.6.1.4.1.318.1.1.26.9.2.3.1.5."+o) }

	t.Run("wrong community", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		write, read := writable(t, v, &agent.Switched{}, nil)
		write.Community = "guessed"
		_, err := switchOutlets(t, write, read, OutletOff, "1")
		if collect.ClassOf(err) != collect.AuthFailed || !strings.Contains(err.Error(), "answers the credential for reading") {
			t.Errorf("%v", err)
		}
		// Neither taken: the PDU does not answer.
		read.Community = "also-guessed"
		if _, err := switchOutlets(t, write, read, OutletOff, "1"); collect.ClassOf(err) != collect.Unreachable {
			t.Errorf("%v", err)
		}
		if apcState(v, "1") != 2 {
			t.Error("switched")
		}
	})
	t.Run("the read community", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		_, read := writable(t, v, &agent.Switched{}, nil)
		got, err := switchOutlets(t, read, read, OutletOff, "1")
		if err != nil || got[0].Err == nil || got[0].Err.Class != collect.Permission || got[0].Sent || got[0].After != "" {
			t.Errorf("%+v %v", got, err)
		}
		if apcState(v, "1") != 2 {
			t.Error("switched")
		}
	})
	t.Run("refuses", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		write, read := writable(t, v, &agent.Switched{Refuse: agent.GenErr}, nil)
		got, err := switchOutlets(t, write, read, OutletOff, "1", "2")
		if err != nil || got[0].Err == nil || got[0].Err.Class != collect.Refused || !strings.Contains(got[0].Err.Detail, "GenErr") || got[1].Err == nil {
			t.Errorf("%+v %v", got, err)
		}
		if apcState(v, "1") != 2 || apcState(v, "2") != 2 {
			t.Error("switched")
		}
	})
	t.Run("answers and does not switch", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		write, read := writable(t, v, &agent.Switched{Stuck: true}, nil)
		got, err := switchOutlets(t, write, read, OutletOff, "1")
		if err != nil || got[0].Err == nil || got[0].Err.Class != collect.NotSeen || !got[0].Sent || got[0].After != OutletOn || !strings.Contains(got[0].Err.Detail, "is on after") {
			t.Errorf("%+v %v", got, err)
		}
		got, err = switchOutlets(t, write, read, OutletCycle, "2")
		if err != nil || got[0].Err == nil || got[0].Err.Class != collect.NotSeen || !strings.Contains(got[0].Err.Detail, "not seen off") {
			t.Errorf("cycle: %+v %v", got, err)
		}
	})
	t.Run("stops answering halfway", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		// Silent from the order to the second outlet on.
		var quiet atomic.Bool
		write, read := writable(t, v, &agent.Switched{}, func(_ int, name string, _ int) agent.Fault {
			if strings.HasSuffix(name, ".26.9.2.4.1.5.2") {
				quiet.Store(true)
			}
			if quiet.Load() {
				return agent.Silent
			}
			return agent.Fine
		})
		got, err := switchOutlets(t, write, read, OutletOff, "1", "2", "3")
		if err != nil {
			t.Fatal(err)
		}
		if r := got[0]; !r.Sent || r.Err == nil || r.Err.Class != collect.Unreachable || !strings.Contains(r.Err.Detail, "did not answer after it") {
			t.Errorf("the one before: %+v", r)
		}
		if r := got[1]; !r.Sent || r.Err == nil || r.Err.Class != collect.Unreachable {
			t.Errorf("the one it stopped at: %+v", r)
		}
		if r := got[2]; r.Sent || r.Err == nil || !strings.Contains(r.Err.Detail, "not sent") {
			t.Errorf("the one after: %+v", r)
		}
		if apcState(v, "1") != 1 || apcState(v, "2") != 2 || apcState(v, "3") != 2 {
			t.Errorf("states %d %d %d", apcState(v, "1"), apcState(v, "2"), apcState(v, "3"))
		}
	})
	t.Run("version 3", func(t *testing.T) {
		v := agent.APC("pdu-a", "ZA1", 1840, 27)
		sw := &agent.Switched{}
		reader := agent.User{Name: "reader", Auth: "sha256", AuthPassword: "read-pass-1", Priv: "aes", PrivPassword: "read-priv-1"}
		writer := agent.User{Name: "switcher", Auth: "sha256", AuthPassword: "write-pass-1", Priv: "aes", PrivPassword: "write-priv-1", Write: true}
		read := serve(t, &agent.Agent{Values: v, Users: []agent.User{reader, writer}, Set: sw.Set})
		read.Community, read.User = "", &collect.SNMPUser{Name: "reader", AuthProtocol: "sha256", AuthPassword: "read-pass-1", PrivProtocol: "aes", PrivPassword: "read-priv-1"}
		write := read
		write.User = &collect.SNMPUser{Name: "switcher", AuthProtocol: "sha256", AuthPassword: "write-pass-1", PrivProtocol: "aes", PrivPassword: "write-priv-1"}
		if got, err := switchOutlets(t, read, read, OutletOff, "1"); err != nil || got[0].Err == nil || got[0].Err.Class != collect.Permission {
			t.Errorf("the user that reads: %+v %v", got, err)
		}
		if got, err := switchOutlets(t, write, read, OutletOff, "1"); err != nil || got[0].Err != nil || got[0].After != OutletOff {
			t.Errorf("the user that writes: %+v %v", got, err)
		}
		bad := write
		bad.User = &collect.SNMPUser{Name: "switcher", AuthProtocol: "sha256", AuthPassword: "not-the-pass", PrivProtocol: "aes", PrivPassword: "write-priv-1"}
		if _, err := switchOutlets(t, bad, read, OutletOn, "1"); collect.ClassOf(err) != collect.AuthFailed {
			t.Errorf("a wrong password: %v", err)
		}
		if apcState(v, "1") != 1 {
			t.Error("switched back")
		}
	})
}
