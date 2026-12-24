package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/collect"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/snmp"
)

// answering is a fakeCollector whose devices answer over SNMP.
type answering struct{ fakeCollector }

func (*answering) target() collect.SNMPTarget {
	return collect.SNMPTarget{Kind: "pdu", Answers: []collect.SNMPAnswer{{OID: "1.3.6.1.4.1.32473.9.1.0", Value: "EX-PDU 24"}, {OID: "1.3.6.1.4.1.32473.9.3.1", Value: 5200}, {OID: "1.3.6.1.4.1.32473.9.3.2", Value: 5300}, {OID: "1.3.6.1.4.1.32473.9.4.1", Value: 3}}}
}

func (a *answering) TryDefinition(ctx context.Context, _ int64, entries []model.SNMPEntry) (*model.SNMPTryResult, error) {
	return snmp.New().TryDefinition(ctx, a.target(), entries)
}

func (a *answering) WalkSNMP(ctx context.Context, _ int64, below, after string) (*model.SNMPWalk, error) {
	return snmp.New().Walk(ctx, a.target(), below, after)
}

// A definition from the command line: what the device answers, what an object can be, a try from the file, the
// file taken in, changed, picked for a device, written out again and deleted.
func TestSNMPDefinitionCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverWith(t, &answering{})); code != 0 {
		t.Fatalf("sign in: %d %s", code, errs)
	}
	c, err := loadClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.do("POST", "/devices", map[string]any{"name": "pdu-x", "kind": "pdu"}, nil); err != nil {
		t.Fatal(err)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 0 || !strings.Contains(strings.Join(strings.Fields(out+errs), " "), want) {
			t.Errorf("%q: %d %s %s, want %q", args, code, out, errs, want)
		}
	}
	fails := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Errorf("%q: %d %s %s, want %q", args, code, out, errs, want)
		}
	}
	says("1.3.6.1.4.1.32473.9.3.1 Integer 5200", "snmp", "walk", "pdu-x", "1.3.6.1.4.1.32473.9")
	says("1 value", "snmp", "walk", "pdu-x", "1.3.6.1.4.1.32473.9", "--after", "1.3.6.1.4.1.32473.9.3.2")
	says("outlet.state a column on, off", "snmp", "facts")

	file := filepath.Join(t.TempDir(), "pdu.json")
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"name":"Example PDU","object_id":"1.3.6.1.4.1.32473.9","entries":[{"fact":"pdu.power_watts","oid":"1.3.6.1.4.1.32473.9.3","scale":0.1,"many":"sum"},{"fact":"outlet.state","oid":"1.3.6.1.4.1.32473.9.4","states":{"1":"on"}}]}`)
	says("pdu.power_watts 1.3.6.1.4.1.32473.9.3 2 5200, 5300 520 W, 530 W", "snmp", "try", "pdu-x", "--file", file)
	says("3 no word for this answer in states", "snmp", "try", "pdu-x", "--file", file)
	says("0 definitions", "snmp", "list")
	says("Added Example PDU: 2 objects, and it fits 0 devices.", "snmp", "import", file)
	fails("already", "snmp", "import", file)
	says("Example PDU is picked for pdu-x.", "snmp", "pick", "example pdu", "pdu-x")
	write(`{"name":"Example PDU","entries":[{"fact":"pdu.power_watts","oid":"1.3.6.1.4.1.32473.9.3.1"}]}`)
	says("Changed Example PDU: 1 object", "snmp", "import", file, "--replace")
	// The device that was picked for it stays.
	says("Example PDU 1 0 pdu-x", "snmp", "list")
	says("Example PDU is picked for no device.", "snmp", "unpick", "Example PDU", "pdu-x")
	says("520", "snmp", "try", "pdu-x", "Example PDU")
	out := filepath.Join(t.TempDir(), "out.json")
	says("Wrote", "snmp", "export", "Example PDU", "--out", out)
	b, err := os.ReadFile(out)
	if err != nil || strings.Contains(string(b), "device") || !strings.Contains(string(b), `"oid": "1.3.6.1.4.1.32473.9.3.1"`) {
		t.Errorf("%s %v", b, err)
	}
	write(`{"name":"Example PDU","rows":[]}`)
	fails("is not a definition", "snmp", "import", file)
	fails("nobody answered", "snmp", "remove", "Example PDU")
	says("Deleted Example PDU.", "snmp", "remove", "Example PDU", "--yes")
	fails("there is no definition", "snmp", "export", "Example PDU")
	fails(`snmp has no "nothing"`, "snmp", "nothing")
}
