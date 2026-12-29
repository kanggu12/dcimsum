package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The chain of power over the API, as the Power page has it: shown, a failure looked at, a
// device's feeds, and the parts recorded, changed and taken away.
func TestPowerChainCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", server(t)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Fatalf("%q: exit %d, %q, %q", args, code, out, errs)
		}
	}
	// The example's chain, each part under the one above it.
	out := ok("power-chain")
	for _, want := range []string{"UPS-A", "  PP-A1", "    A1-02", "      pdu-a02-a", "A01", "1 device has all its power cables through one part"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q not in\n%s", want, out)
		}
	}
	if strings.Index(out, "PP-A1") > strings.Index(out, "UPS-B") {
		t.Fatalf("a panel of A after UPS-B:\n%s", out)
	}
	var chain struct {
		Nodes []struct {
			Level string `json:"level"`
		} `json:"nodes"`
	}
	if json.Unmarshal([]byte(ok("power-chain", "--rack", "A01", "--json")), &chain) != nil || len(chain.Nodes) != 8 {
		t.Fatalf("%+v", chain)
	}
	if out := ok("power-chain", "feeds", "cn020"); !strings.Contains(out, "PSU2") || !strings.Contains(out, "All of its power cables come through the pdu pdu-a02-a") {
		t.Fatalf("%s", out)
	}
	if out := ok("power-chain", "fail", "source", "UPS-A"); !strings.Contains(out, "dark 1, left on one way 65") || !strings.Contains(out, "cn020") || !strings.Contains(out, "1 of 2") {
		t.Fatalf("%s", out)
	}
	if out := ok("power-chain", "fail", "pdu", "pdu-a02-a"); !strings.Contains(out, "dark 1, left on one way 10") {
		t.Fatalf("%s", out)
	}
	refused(`there is no source "UPS-C"`, "power-chain", "fail", "source", "UPS-C")
	refused(`"rack" is not a part of the chain`, "power-chain", "fail", "rack", "A01")
	// Recorded, changed and taken away.
	ok("power-chain", "add", "source", "Utility", "--kind", "utility", "--side", "C")
	ok("power-chain", "add", "panel", "PP-C1", "--room", "Hall B", "--source", "Utility", "--volts", "400", "--amps", "63")
	ok("power-chain", "add", "circuit", "PP-C1/C1-01", "--volts", "230", "--amps", "16", "--breaker", "1")
	refused("name the circuit with its panel", "power-chain", "add", "circuit", "C1-02", "--volts", "230", "--amps", "16")
	// The next ones are as the last one is, their names and breakers counting on.
	if out := ok("power-chain", "add", "circuit", "PP-C1/C1-02", "--breaker", "2", "--count", "3"); !strings.Contains(out, "Added 3 circuits, C1-02 to C1-04") {
		t.Fatalf("%s", out)
	}
	if out := ok("power-chain", "--room", "Hall B"); strings.Count(out, "3.7") < 4 {
		t.Fatalf("not 4 circuits of 230 V 16 A:\n%s", out)
	}
	refused("already", "power-chain", "add", "circuit", "PP-C1/C1-04", "--count", "2")
	refused("--count is how many circuits", "power-chain", "add", "panel", "PP-C2", "--room", "Hall B", "--count", "2")
	for _, name := range []string{"C1-02", "C1-03", "C1-04"} {
		ok("power-chain", "remove", "circuit", "PP-C1/"+name)
	}
	ok("power-chain", "set", "circuit", "C1-01", "--amps", "20", "--name", "C1-1")
	ok("power-chain", "plug", "pdu-a03-a", "C1-1")
	if out := ok("power-chain", "feeds", "pdu-a03-a"); !strings.Contains(out, "no power cables") {
		t.Fatalf("%s", out)
	}
	if out := ok("power-chain", "--room", "Hall B"); !strings.Contains(out, "C1-1") || !strings.Contains(out, "pdu-a03-a") || !strings.Contains(out, "4.6") {
		t.Fatalf("%s", out)
	}
	refused("plugged into the outlets of one", "power-chain", "plug", "cn001", "C1-1")
	ok("power-chain", "plug", "pdu-a03-a", "--out")
	ok("power-chain", "set", "panel", "PP-C1", "--source", "")
	// A whole room in one go: tried first, then made, and nothing of it twice.
	refused("say which ways power comes", "power-chain", "build", "--room", "Hall B", "--volts", "230", "--amps", "32")
	refused("write it as A=SOURCE/PANEL", "power-chain", "build", "--room", "Hall B", "--side", "E=UPS-E", "--volts", "230", "--amps", "32")
	build := []string{"power-chain", "build", "--room", "Hall B", "--side", "E", "--side", "F=Mains F/MDP", "--volts", "230", "--amps", "32"}
	if out := ok(append(build, "--dry-run")...); !strings.Contains(out, "nothing was changed. This would make 2 sources, 2 panels") {
		t.Fatalf("%s", out)
	}
	refused(`there is no source "UPS-E"`, "power-chain", "fail", "source", "UPS-E")
	if out := ok(build...); !strings.Contains(out, "\nMade 2 sources, 2 panels") || !strings.Contains(out, ", new") {
		t.Fatalf("%s", out)
	}
	if out := ok(build...); !strings.Contains(out, "Made 0 sources, 0 panels, 0 circuits and 0 PDUs") || !strings.Contains(out, "fed already") {
		t.Fatalf("%s", out)
	}
	for _, part := range [][2]string{{"panel", "PDP-E"}, {"panel", "MDP"}, {"source", "UPS-E"}, {"source", "Mains F"}} {
		ok("power-chain", "remove", part[0], part[1])
	}
	// A panel of the same name in another room is named with its room.
	ok("power-chain", "add", "panel", "PP-A1", "--room", "Hall B")
	// With no circuit before it and no rating of the panel, the voltage has to be said.
	refused("volts", "power-chain", "add", "circuit", "PP-A1/X-1", "--room", "Hall B", "--amps", "16")
	refused("is the name of 2", "power-chain", "remove", "panel", "PP-A1")
	ok("power-chain", "remove", "panel", "Hall B/PP-A1")
	ok("power-chain", "remove", "panel", "Hall B/PP-C1")
	ok("power-chain", "remove", "source", "Utility")
	refused("say what to change", "power-chain", "set", "source", "UPS-A")
	refused(`power-chain has no "list"`, "power-chain", "list")
	if out := ok("audit", "--entity", "power_circuit"); !strings.Contains(out, "C1-1") {
		t.Fatalf("%s", out)
	}
}

// The UPSes and cooling units of the example as they answer, and which device an object of the
// plan stands for, set and taken away.
func TestPlantCommands(t *testing.T) {
	ownConfig(t)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", serverOf(t, nil, true)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	ok := func(args ...string) string {
		t.Helper()
		out, errs, code := cli(t, "", args...)
		if code != 0 {
			t.Fatalf("%q: exit %d: %s", args, code, errs)
		}
		return out
	}
	refused := func(want string, args ...string) {
		t.Helper()
		if out, errs, code := cli(t, "", args...); code != 1 || !strings.Contains(errs, want) {
			t.Fatalf("%q: exit %d, %q, %q", args, code, out, errs)
		}
	}
	// The UPSes and cooling units of the example, and those of one room.
	if out := ok("power-chain", "units"); !strings.Contains(out, "ups-a") || !strings.Contains(out, "on mains") || !strings.Contains(out, "UPS-A") || !strings.Contains(out, "alarm: Air filter clogged") {
		t.Fatalf("%s", out)
	}
	if out := ok("power-chain", "units", "--room", "Hall B"); !strings.Contains(out, "inrow-1") || strings.Contains(out, "crah-1") {
		t.Fatalf("%s", out)
	}
	// What stands for which device on the plan, set and taken away; a cooling unit stands for no UPS.
	if out := ok("power-chain", "tie", "--room", "Hall A", "UPS-B", "--none"); !strings.Contains(out, "UPS-B stands for no device now") {
		t.Fatalf("%s", out)
	}
	ok("power-chain", "tie", "--room", "Hall A", "ups-b", "ups-b")
	refused("of the kind cooling", "power-chain", "tie", "--room", "Hall A", "CRAH 1", "ups-a")
	refused("there is no UPS, cooling unit or sensor", "power-chain", "tie", "--room", "Hall A", "Door", "ups-a")
	refused("say which object", "power-chain", "tie", "UPS-B", "ups-b")

}
