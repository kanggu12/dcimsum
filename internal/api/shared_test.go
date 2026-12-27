package api

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// Many who ask at once get one answer, and who asks after a write gets one that was begun after it, also while the one
// from before is still being worked out.
func TestKeptIsTheSameUntilAWrite(t *testing.T) {
	st := newEnv(t).st
	ctx := context.Background()
	var k kept[int32]
	var calls atomic.Int32
	hold := make(chan struct{})
	slow := func(context.Context) (int32, error) {
		n := calls.Add(1)
		<-hold
		return n, nil
	}
	started := func(n int32) {
		for end := time.Now().Add(5 * time.Second); calls.Load() < n; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("worked out %d times, and not a time %d", calls.Load(), n)
			}
		}
	}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if v, err := k.same(ctx, st, "all", time.Minute, slow); v != 1 || err != nil {
				t.Errorf("one of many got %d, %v", v, err)
			}
		})
	}
	started(1)
	close(hold)
	wg.Wait()
	written := func() {
		t.Helper()
		if err := st.Write(ctx, func(tx *sql.Tx) error { return st.SetMeta(ctx, tx, "of a test", "1") }); err != nil {
			t.Fatal(err)
		}
	}
	// One is being worked out as something is written.
	written()
	hold = make(chan struct{})
	old := hold
	wg.Go(func() {
		if v, err := k.same(ctx, st, "all", time.Minute, slow); v != 2 || err != nil {
			t.Errorf("who asked before the write got %d, %v", v, err)
		}
	})
	started(2)
	written()
	at := func(context.Context) (int32, error) { return calls.Add(1), nil }
	// It does not wait for that one.
	soon, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if v, err := k.same(soon, st, "all", time.Minute, at); v != 3 || err != nil {
		t.Errorf("after the write: %d, %v", v, err)
	}
	close(old)
	wg.Wait()
	if v, err := k.same(ctx, st, "all", time.Minute, at); v != 3 || err != nil {
		t.Errorf("asked again: %d, %v", v, err)
	}
	// A write that came to nothing changed nothing.
	if err := st.Write(ctx, func(*sql.Tx) error { return context.Canceled }); err == nil {
		t.Fatal("it was written")
	}
	if v, _ := k.same(ctx, st, "all", time.Minute, at); v != 3 {
		t.Errorf("after a write that failed: %d", v)
	}
}

// sharedReads are the questions whose answers are shared.
var sharedReads = []string{"/overview", "/racks", "/racks?stats=true", "/racks?room_id=1&stats=true"}

// shares asks as each person before and after a change, and holds what they get against an answer that was kept by nobody.
// It gives how many of the first one's answers the change made others.
func shares(t *testing.T, what string, servers []*env, people []*client, change func()) (other int) {
	t.Helper()
	ask := func(c *client, path string) []byte { return c.do("GET", path, nil).want(t, 200).raw }
	before := map[string][]byte{}
	for i, c := range people {
		for _, path := range sharedReads {
			before[fmt.Sprint(i, path)] = ask(c, path)
			// Now it is there to be kept.
			if again := ask(c, path); !bytes.Equal(again, before[fmt.Sprint(i, path)]) {
				t.Errorf("%s, before: %s for %d is not the same twice\n%s\n%s", what, path, i, before[fmt.Sprint(i, path)], again)
			}
		}
	}
	change()
	for i, c := range people {
		for _, path := range sharedReads {
			got := ask(c, path)
			for _, e := range servers {
				e.srv.overviews.forget()
				e.srv.racks.forget()
			}
			if alone := ask(c, path); !bytes.Equal(got, alone) {
				t.Errorf("%s: %s for %d is\n%s\nand worked out anew\n%s", what, path, i, got, alone)
			}
			if i == 0 && !bytes.Equal(got, before[fmt.Sprint(i, path)]) {
				other++
			}
		}
	}
	return other
}

// everyChange is what the answers go by, one after the other: devices, racks, cables between racks, readings of power and teams.
// say is called with each.
func everyChange(t *testing.T, e *env, a *client, say func(what string, change func())) {
	t.Helper()
	id := func(r reply) int64 { return int64(r.want(t, 201).body["id"].(float64)) }
	version := func(path string) string {
		return fmt.Sprintf("%q", fmt.Sprint(a.do("GET", path, nil).want(t, 200).body["version"]))
	}
	reads := func(device int64, source string, facts map[string]any) {
		ctx := context.Background()
		if err := e.st.Write(ctx, func(tx *sql.Tx) error {
			run, err := e.st.StartRun(ctx, tx, device, source, "full", nil)
			if err != nil {
				return err
			}
			return e.st.FinishRun(ctx, tx, run, device, source, &store.Observation{Facts: facts, Owned: func(string) bool { return true }}, "ok", "", "", 1)
		}); err != nil {
			t.Fatal(err)
		}
	}
	server := func(name string, rack, unit int64) map[string]any {
		return map[string]any{"name": name, "kind": "server", "status": "active", "rack_id": rack, "position_u": unit, "bmc_address": fmt.Sprintf("192.0.2.%d", rack), "bmc_protocol": "redfish"}
	}
	var one, two, pdu, cable, rack int64
	say("a device comes", func() { one = id(a.do("POST", "/devices", server("n1", 1, 1))) })
	say("another in the next rack", func() { two = id(a.do("POST", "/devices", server("n2", 2, 1))) })
	say("a PDU", func() {
		pdu = id(a.do("POST", "/devices", map[string]any{"name": "p1", "kind": "pdu", "status": "active", "rack_id": 1, "snmp_address": "192.0.2.9", "snmp_enabled": true}))
	})
	say("a BMC says its power", func() {
		reads(one, "redfish", map[string]any{"bmc.power_watts": 300.0, "bmc.power_state": "on", "bmc.temps": []any{map[string]any{"name": "Inlet Temp", "celsius": 24.0}}})
	})
	say("the PDU says what it feeds", func() { reads(pdu, "snmp", map[string]any{"pdu.power_watts": 450.0}) })
	// From here on what the PDU says is of two racks, and counts for neither.
	say("a cord to the next rack", func() {
		cable = id(a.do("POST", "/cables", map[string]any{"kind": "power", "a": map[string]any{"device_id": pdu, "port": "1"}, "b": map[string]any{"device_id": two, "port": "PSU1"}}))
	})
	say("the cord goes", func() {
		a.do("DELETE", fmt.Sprintf("/cables/%d", cable), nil, "If-Match", version(fmt.Sprintf("/cables/%d", cable))).want(t, 204)
	})
	say("a device moves to another rack", func() {
		v := a.do("GET", fmt.Sprintf("/devices/%d", one), nil).want(t, 200).body["version"]
		a.do("POST", "/devices/move", map[string]any{"items": []map[string]any{{"id": one, "version": v, "rack_id": 2, "position_u": 10}}}).want(t, 200)
	})
	say("a device is marked failed", func() {
		v := a.do("GET", fmt.Sprintf("/devices/%d", one), nil).want(t, 200).body["version"]
		a.do("POST", "/devices/bulk", map[string]any{"items": []map[string]any{{"id": one, "version": v}}, "set": map[string]any{"status": "failed"}}).want(t, 200)
	})
	say("a rack comes", func() {
		rack = id(a.do("POST", "/racks", map[string]any{"room_id": 1, "name": "A03", "x_mm": 1200, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42, "power_budget_w": 100}))
	})
	say("a team has a rack", func() {
		team := id(a.do("POST", "/teams", map[string]any{"name": "Blue"}))
		a.do("POST", "/teams/assign", map[string]any{"team_id": team, "racks": []int64{2}, "devices": []int64{}}).want(t, 200)
	})
	say("a rack goes", func() {
		a.do("DELETE", fmt.Sprintf("/racks/%d", rack), nil, "If-Match", version(fmt.Sprintf("/racks/%d", rack))).want(t, 204)
	})
	say("a device goes", func() {
		a.do("DELETE", fmt.Sprintf("/devices/%d", two), nil, "If-Match", version(fmt.Sprintf("/devices/%d", two))).want(t, 204)
	})
}

// The overview and the list of racks are after every change what they would be if nobody had asked before it, for each
// person by what they see.
func TestSharedAnswersAreNeverOld(t *testing.T) {
	e := newEnv(t)
	a := e.setup()
	planOf(a)
	room := int64(a.do("POST", "/rooms", map[string]any{"site_id": 1, "name": "Annex", "width_mm": 10000, "depth_mm": 8000}).want(t, 201).body["id"].(float64))
	a.do("POST", "/racks", map[string]any{"room_id": room, "name": "B01", "x_mm": 0, "y_mm": 0, "width_mm": 600, "depth_mm": 1200, "height_u": 42}).want(t, 201)
	made := a.do("POST", "/users", map[string]any{"username": "some", "password": "a long password", "role": "viewer", "everywhere": false, "places": []map[string]any{{"room_id": room, "role": "viewer"}}}).want(t, 201)
	some := e.client()
	some.csrf = some.do("POST", "/auth/login", map[string]any{"username": "some", "password": "a long password"}).want(t, 200).body["csrf"].(string)
	people := []*client{a, e.user(a, "all", "viewer"), some}
	everyChange(t, e, a, func(what string, change func()) {
		t.Helper()
		if shares(t, what, []*env{e}, people, change) == 0 {
			t.Errorf("%s: no answer is another one for it", what)
		}
	})
	// Who is given another room sees that one, and nothing that was kept for the first.
	was := some.do("GET", "/racks", nil).want(t, 200).raw
	shares(t, "another room is given", []*env{e}, people, func() {
		user := fmt.Sprintf("/users/%v", made.body["id"])
		a.do("PUT", user, map[string]any{"role": "viewer", "everywhere": false, "places": []map[string]any{{"room_id": 1, "role": "viewer"}}, "disabled": false, "display_name": ""},
			"If-Match", fmt.Sprintf("%q", fmt.Sprint(made.body["version"]))).want(t, 200)
	})
	if now := some.do("GET", "/racks", nil).want(t, 200); bytes.Equal(was, now.raw) || len(now.body["items"].([]any)) != 2 {
		t.Errorf("with the other room: %s", now.raw)
	}
}

// Of two servers on one database, one answers with what was changed at the other as soon as that is done.
func TestSharedAnswersOfTwoServers(t *testing.T) {
	dir := t.TempDir()
	where := storetest.Where(t, filepath.Join(dir, "dcimsum.db"))
	if store.KindOf(where) == store.SQLite {
		t.Skip("a file has one server")
	}
	e := newEnvOn(t, dir, where)
	a := e.setup()
	planOf(a)
	other := newEnvOn(t, t.TempDir(), where)
	b := other.client()
	b.do("POST", "/auth/login", map[string]any{"username": "admin", "password": "correct horse battery"}).want(t, 200)
	everyChange(t, e, a, func(what string, change func()) {
		t.Helper()
		if shares(t, what, []*env{e, other}, []*client{b, a}, change) == 0 {
			t.Errorf("%s: no answer is another one for it", what)
		}
	})
}
