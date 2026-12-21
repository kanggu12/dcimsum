package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/api"
	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/events"
	"github.com/kanggu12/dcimsum/internal/example"
	"github.com/kanggu12/dcimsum/internal/jobs"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Orders through the outlets of PDUs from the command line, on the example, whose PDUs switch their
// outlets in memory: a switch without a BMC by every outlet of its power cables, and one outlet of a
// PDU alone.
func TestOutletCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	waitPause = 50 * time.Millisecond
	url := serverFor(t, true, func(st *store.Store, v *vault.Vault, jm *jobs.Manager, ev *events.Broker, w *example.World) api.Collector {
		w.SetPace(time.Millisecond)
		m := collect.New(st, v, jm, ev, nil, nil, nil)
		m.SetStandin(w)
		return m
	})
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}

	// What is not an order for outlets, and an outlet without one PDU, are refused before anything
	// is asked.
	for _, args := range [][]string{
		{"power", "off", "leaf-a01", "--outlets"},
		{"power", "restart", "leaf-a01", "--outlets"},
		{"power", "force-off", "leaf-a01", "--outlets", "--outlet", "1"},
		{"power", "force-off", "pdu-a01-a", "pdu-a01-b", "--outlet", "1"},
		{"power", "force-off", "pdu-a01-a", "--outlet", "1", "--drain"},
		{"power", "force-restart", "pdu-a01-a", "--outlet", "1", "--put-back"},
	} {
		if _, errs, code := cli(t, "", args...); code != 1 || !strings.HasPrefix(errs, "dcimsum: ") || strings.Contains(errs, "Go on?") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
	// One outlet with drain says how to drain the device in it.
	if _, errs, _ := cli(t, "", "power", "force-off", "pdu-a01-a", "--outlet", "1", "--drain"); !strings.Contains(errs, "name the device with --outlets") {
		t.Errorf("--outlet --drain: %s", errs)
	}

	// The outlets are said before it asks, and no answer switches nothing.
	_, errs, code := cli(t, "", "power", "force-off", "leaf-a01", "--outlets")
	if code != 1 || !strings.Contains(errs, "leaf-a01 PSU1 is in pdu-a01-a outlet ") || !strings.Contains(errs, "(on)") || !strings.Contains(errs, "nothing was done") {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code := cli(t, "leaf-a01\n", "power", "force-off", "leaf-a01", "--outlets")
	if code != 0 || !strings.Contains(out, "leaf-a01  done, the PDU shows it") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "power", "on", "leaf-a01", "--outlets", "--yes", "--json"); code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	} else {
		var list []powerAction
		if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 || list[0].State != "confirmed" || list[0].Via != "outlets" || list[0].After != "on" {
			t.Errorf("%v %s", err, out)
		}
	}

	// One outlet of a PDU, named with the PDU.
	out, errs, code = cli(t, "", "power", "force-off", "pdu-a01-a", "--outlet", "1", "--yes", "--json")
	var list []powerAction
	if err := json.Unmarshal([]byte(out), &list); err != nil || code != 0 || len(list) != 1 || list[0].Via != "outlet" || list[0].Outlet != "1" || list[0].State != "confirmed" {
		t.Fatalf("%d %v %s %s", code, err, out, errs)
	}
	if out, errs, code := cli(t, "", "power", "on", "pdu-a01-a", "--outlet", "1", "--yes"); code != 0 || !strings.Contains(out, "pdu-a01-a  done, the PDU shows it") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
}
