package main

import (
	"encoding/json"
	"fmt"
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

// Orders from the command line to the machines of the example, which exist in memory only: the
// manager has no side that could reach a real one.
func TestPowerCommands(t *testing.T) {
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
	out, errs, code := cli(t, "", "power", "status", "cn001", "CN007")
	if code != 0 || !strings.Contains(out, "cn001  on") || !strings.Contains(out, "cn007  off") {
		t.Fatalf("%d %s %s", code, out, errs)
	}

	// Without --yes it says what would happen to what, and nothing happens unless it is told so.
	for _, c := range []struct {
		answer string
		args   []string
		asks   string
	}{
		{"", []string{"off", "cn001"}, "Shut down the operating system and turn off:\n  cn001\nGo on? [y/N]"},
		{"n\n", []string{"off", "cn001"}, "Go on?"},
		{"y\n", []string{"force-off", "cn001"}, "Type the device's name"},
		{"y\n", []string{"off", "cn001", "cn002"}, "Type how many devices"},
	} {
		_, errs, code := cli(t, c.answer, append([]string{"power"}, c.args...)...)
		if code != 1 || !strings.Contains(errs, c.asks) || !strings.Contains(errs, "nothing was done") {
			t.Errorf("%v answered %q: %d %s", c.args, c.answer, code, errs)
		}
	}
	// Who is signed in is said first: of so many machines there is somebody on a few. Turning a machine
	// on ends nobody's work.
	many := []string{}
	for i := range 48 {
		many = append(many, fmt.Sprintf("cn%03d", i+1))
	}
	if _, errs, _ := cli(t, "", append([]string{"power", "restart"}, many...)...); !strings.Contains(errs, " signed in as of ") || strings.Index(errs, "signed in as of") > strings.Index(errs, "Restart the operating system") {
		t.Errorf("who is signed in: %s", errs)
	}
	if _, errs, _ := cli(t, "", append([]string{"power", "on"}, many...)...); strings.Contains(errs, "signed in") {
		t.Errorf("turning on asks who is signed in: %s", errs)
	}
	if out, _, _ := cli(t, "", "power", "status", "cn001"); !strings.Contains(out, "cn001  on") {
		t.Fatalf("an order nobody confirmed was sent: %s", out)
	}

	if out, errs, code := cli(t, "cn001\n", "power", "force-off", "cn001"); code != 0 || !strings.Contains(out, "cn001  done, the BMC shows it") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, code := cli(t, "", "devices", "cn001"); code != 0 || !strings.Contains(out, "off") {
		t.Errorf("the list still has it on: %s", out)
	}
	out, errs, code = cli(t, "2\n", "power", "on", "cn001", "cn002")
	if code != 0 || !strings.Contains(out, "cn001  done") || !strings.Contains(out, "cn002  it was that way already") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if strings.Index(out, "cn001") > strings.Index(out, "cn002") {
		t.Errorf("not in the order they were named: %s", out)
	}
	// One that cannot work is said to have failed, also to a script.
	out, errs, code = cli(t, "", "power", "restart", "cn023", "--yes", "--json")
	var list []powerAction
	if err := json.Unmarshal([]byte(out), &list); err != nil || code != 1 || len(list) != 1 || list[0].State != "failed" || list[0].Class != "is_off" {
		t.Fatalf("%d %v %s %s", code, err, out, errs)
	}

	if out, errs, code := cli(t, "y\n", "boot", "cn001", "network"); code != 0 || !strings.Contains(errs, "Start from network the next time") || !strings.Contains(out, "done") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, code := cli(t, "", "identify", "cn001", "on", "--yes"); code != 0 {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, _ := cli(t, "", "power", "status", "cn001"); !strings.Contains(out, "network (once)") {
		t.Errorf("the status: %s", out)
	}

	// A whole rack: its devices with a BMC, and nothing that has none.
	_, errs, _ = cli(t, "", "power", "on", "--rack", "A01")
	if !strings.Contains(errs, "Turn on:\n") || !strings.Contains(errs, "Type how many devices") {
		t.Errorf("a whole rack: %s", errs)
	}

	for _, args := range [][]string{{"power"}, {"power", "explode", "cn001"}, {"power", "on"}, {"power", "on", "nobody"}, {"power", "on", "--rack", "nowhere"},
		{"boot", "cn001", "floppy"}, {"boot", "cn001"}, {"identify", "cn001", "maybe"}} {
		if _, errs, code := cli(t, "", args...); code != 1 || !strings.HasPrefix(errs, "dcimsum: ") {
			t.Errorf("%v: %d %s", args, code, errs)
		}
	}
}
