package main

import (
	"encoding/csv"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
)

// What is wrong with the devices and how they have been doing, from the command line.
func TestIssuesAndMetrics(t *testing.T) {
	ownConfig(t)
	url := serverOf(t, nil, true)
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}

	out, errs, code := cli(t, "", "issues", "--level", "critical")
	if code != 0 || !strings.Contains(out, "cn017") || !strings.Contains(out, "PSU2") || strings.Contains(out, "warning") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	// One said to be known goes from the list of those nobody has seen, and comes back.
	out, _, code = cli(t, "", "issues", "--code", "filesystem", "--json")
	var list []issue
	if err := json.Unmarshal([]byte(out), &list); code != 0 || err != nil || len(list) != 1 || list[0].Device != "cn005" {
		t.Fatalf("%d %v %s", code, err, out)
	}
	id := strconv.FormatInt(list[0].ID, 10)
	if out, errs, code := cli(t, "", "issues", "--ack", id, "--note", "asked the owner"); code != 0 || !strings.Contains(out, "Acknowledged: cn005") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, errs, _ := cli(t, "", "issues", "--unacknowledged", "--code", "filesystem"); strings.Contains(out, "cn005") || !strings.Contains(errs, "0 issues") {
		t.Fatalf("still listed: %s %s", out, errs)
	}
	if out, _, _ := cli(t, "", "issues", "cn005"); !strings.Contains(out, "admin (token ") || !strings.Contains(out, ": asked the owner") {
		t.Fatalf("who knows of it is not said: %s", out)
	}
	if out, _, code := cli(t, "", "issues", "--unack", id); code != 0 || !strings.Contains(out, "No longer acknowledged") {
		t.Fatalf("%d %s", code, out)
	}
	if _, errs, code := cli(t, "", "issues", "--ack", "999999"); code != 1 || !strings.Contains(errs, "dcimsum:") {
		t.Fatalf("a fault that is not there: %d %s", code, errs)
	}

	out, errs, code = cli(t, "", "metrics", "gpu05", "--metric", "gpu.temp,power.draw")
	if code != 0 || !strings.Contains(out, "gpu.temp") || !strings.Contains(out, "power.draw") || strings.Contains(out, "cpu.busy") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, _, code = cli(t, "", "metrics", "gpu05", "--hours", "6", "--csv")
	rows, err := csv.NewReader(strings.NewReader(out)).ReadAll()
	if code != 0 || err != nil || len(rows) < 100 || strings.Join(rows[0], ",") != "time,metric,part,unit,min,avg,max" {
		t.Fatalf("%d %v, %d rows", code, err, len(rows))
	}
	if _, errs, code := cli(t, "", "metrics"); code != 1 || !strings.Contains(errs, "name one device") {
		t.Fatalf("%d %s", code, errs)
	}
	if _, errs, code := cli(t, "", "metrics", "gpu05", "--metric", "nonsense"); code != 1 {
		t.Fatalf("a metric nobody knows: %d %s", code, errs)
	}
	if out, _, code := cli(t, "", "rack-metrics", "A01", "--measure", "power"); code != 0 || !strings.Contains(out, "cn001") || !strings.Contains(out, " watts") {
		t.Fatalf("%d %s", code, out)
	}
	// What is counted is told as how many there were, and a state by its word.
	if out, _, code := cli(t, "", "metrics", "gpu05", "--metric", "gpu.limit", "--since", "12h"); code != 0 || !strings.Contains(out, "heat") {
		t.Fatalf("%d %s", code, out)
	}
	if out, _, code := cli(t, "", "metrics", "cn021", "--metric", "net.errors", "--hours", "336"); code != 0 || !strings.Contains(out, " in all") {
		t.Fatalf("%d %s", code, out)
	}
	if out, errs, code := cli(t, "", "timeline", "cn019", "--hours", "6"); code != 0 || !strings.Contains(out, "ssh") || !strings.Contains(out, "critical") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if out, _, code := cli(t, "", "forecast", "st01"); code != 0 || !strings.Contains(out, "/srv/pool") || !strings.Contains(out, " days") {
		t.Fatalf("%d %s", code, out)
	}
	if out, _, code := cli(t, "", "issues", "--by-time", "--since", "2d"); code != 0 || !strings.Contains(out, "CRITICAL") || strings.Count(out, "\n") < 20 {
		t.Fatalf("%d %s", code, out)
	}
	if out, _, code := cli(t, "", "issues", "--closed", "--since", "40h"); code != 0 || !strings.Contains(out, "cn003") || strings.Contains(out, "cn036") {
		t.Fatalf("%d %s", code, out)
	}
	if out, _, code := cli(t, "", "issues", "gpu02", "--by-time", "--closed", "--since", "9d"); code != 0 || strings.Count(out, "  0         1        ") != 1 {
		t.Fatalf("one that is over: %d %s", code, out)
	}
	// A device that nothing reads has no readings, and says so.
	if _, errs, code := cli(t, "", "metrics", "pp-a01"); code != 0 && !strings.Contains(errs, "no device") {
		t.Fatalf("%d %s", code, errs)
	}
}

// The connections to a device, each with what came of it; one that does not open ends the
// command with a failure, so that a script can wait for a machine.
// The sizes are those of the web pages: a port in bits, a disk by 1024s.
func TestShort(t *testing.T) {
	for _, c := range []struct {
		v      float64
		metric string
		unit   string
		want   string
	}{
		{1.2e9, "net.rx", "bytes_per_sec", "9.6 Gb/s"}, {0, "net.tx", "bytes_per_sec", "0 b/s"}, {125e6, "net.rx", "bytes_per_sec", "1 Gb/s"},
		{1536, "disk.read", "bytes_per_sec", "1.5 KiB/s"}, {512, "disk.read", "bytes_per_sec", "512 B/s"}, {300 << 20, "disk.write", "bytes_per_sec", "300 MiB/s"},
		{41.5, "temp.inlet", "celsius", "41.5 C"},
	} {
		if got := short(&c.v, c.metric, c.unit); got != c.want {
			t.Errorf("%g of %s: %q, want %q", c.v, c.metric, got, c.want)
		}
	}
	if got := short(nil, "net.rx", "bytes_per_sec"); got != "" {
		t.Errorf("no reading: %q", got)
	}
}

func TestCheck(t *testing.T) {
	ownConfig(t)
	url := serverWith(t, &fakeCollector{})
	t.Setenv("DCIMSUM_SERVER", "")
	t.Setenv("DCIMSUM_TOKEN", "")
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", url); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code := cli(t, "", "check", "cn001")
	if code != 1 || !strings.Contains(out, "OpenSSH_9.6") || !strings.Contains(out, "jump.example") || !strings.Contains(out, "no answer") ||
		!strings.Contains(errs, "1 of 2 connections did not open") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if _, errs, code := cli(t, "", "check"); code != 1 || !strings.Contains(errs, "name the devices") {
		t.Fatalf("%d %s", code, errs)
	}
}
