package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// The search finds what is written on a breaker, on a box and in a job's steps, on a server with
// the example.
func TestSearchCommand(t *testing.T) {
	ownConfig(t)
	if _, errs, code := cli(t, "correct horse battery\n", "login", "--user", "admin", server(t)); code != 0 {
		t.Fatalf("%d %s", code, errs)
	}
	out, errs, code := cli(t, "", "search", "A1-02")
	if code != 0 || !strings.Contains(out, "circuit") || !strings.Contains(out, "PP-A1") || !strings.Contains(errs, "found") {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	out, errs, code = cli(t, "", "search", "gpu09", "--kind", "work_order", "--json")
	var hits []map[string]any
	if code != 0 || json.Unmarshal([]byte(out), &hits) != nil || len(hits) != 1 || hits[0]["state"] != "planned" {
		t.Fatalf("%d %s %s", code, out, errs)
	}
	if _, errs, code := cli(t, "", "search"); code != 1 || !strings.Contains(errs, "give the text") {
		t.Fatalf("%d %s", code, errs)
	}
}
